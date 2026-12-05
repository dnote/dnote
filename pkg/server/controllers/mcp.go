/* Copyright 2026 Dnote Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package controllers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/buildinfo"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/log"
	mw "github.com/dnote/dnote/pkg/server/middleware"
)

// mcpProtocolVersions are the MCP protocol versions the server supports, newest first.
var mcpProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// mcpMaxBodySize is the largest request body the MCP endpoint reads.
const mcpMaxBodySize = 1 << 20

// mcpMaxResultRunes is the most characters a tool result can have.
const mcpMaxResultRunes = 100000

// JSON-RPC error codes.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
)

// MCP serves the Model Context Protocol over HTTP so that AI clients can use
// a user's notes with an API token.
type MCP struct {
	app *app.App
}

// NewMCP creates a new MCP controller.
func NewMCP(app *app.App) *MCP {
	return &MCP{app: app}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// mcpCall is the user and token of an MCP request.
type mcpCall struct {
	user  database.User
	token database.APIToken
}

// mcpTool is a tool that MCP clients can call.
type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`
	scopes      []string
	run         func(a *app.App, user database.User, args json.RawMessage) (any, error)
}

// toolError is an error that is shown to the model as the tool result.
type toolError string

func (e toolError) Error() string { return string(e) }

func objSchema(required []string, props map[string]any) map[string]any {
	ret := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		ret["required"] = required
	}
	return ret
}

// readOnly marks a tool that does not change data.
var readOnly = map[string]any{"readOnlyHint": true, "openWorldHint": false}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func strListProp(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

// whereProp describes conditions on fields.
var whereProp = strListProp("Only return notes whose fields match all of these conditions: key=value (the field has the value, or is a list containing it), key!=value (it doesn't, including notes without the field), or key (the note has the field). Example: [\"status=ready\", \"tags=bgp\"].")

// fieldValuesProp describes fields given as a JSON object.
func fieldValuesProp(desc string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"description":          desc,
		"additionalProperties": map[string]any{"anyOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, map[string]any{"type": "null"}}},
	}
}

// fieldItemsProp describes list items to add to or remove from fields.
func fieldItemsProp(desc string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"description":          desc,
		"additionalProperties": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	}
}

// fieldsDoc explains fields to agents.
const fieldsDoc = " Notes have fields: a map from a key (lowercase letters, digits, _ and -, starting with a letter) to a string or a list of strings, such as {\"status\": \"ready\", \"tags\": [\"bgp\"]}."

var addsData = map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false}

// changesData marks a tool that changes or removes data.
var changesData = map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false}

// mcpTools call the same code as the API endpoints they are named after, and
// return the same JSON.
var mcpTools = []mcpTool{
	{
		Name:        "list_books",
		Annotations: readOnly,
		Description: "List the user's books on the Dnote server, like GET /v3/books. Books group notes, like folders.",
		InputSchema: objSchema(nil, map[string]any{
			"name": strProp("Only return books whose name contains this text."),
		}),
		scopes: []string{database.ScopeReadBook},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p listBooksParams
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return listBooks(a, user, p)
		},
	},
	{
		Name:        "create_book",
		Annotations: addsData,
		Description: "Create a book on the Dnote server, like POST /v3/books. The name cannot contain spaces or be only numbers.",
		InputSchema: objSchema([]string{"name"}, map[string]any{
			"name": strProp("The book name."),
		}),
		scopes: []string{database.ScopeAddBook},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p createBookPayload
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return createBook(a, user, p)
		},
	},
	{
		Name:        "list_notes",
		Annotations: readOnly,
		Description: "List the user's notes on the Dnote server, like GET /v3/notes. With q, returns notes that have every word in their content, with snippets of the matches. With where, returns notes whose fields match." + fieldsDoc,
		InputSchema: objSchema(nil, map[string]any{
			"where": whereProp,
			"q":     strProp("Words to search for in the note content. Field values are not searched: use where."),
			"book":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only return notes in these books, by name."},
			"page":  map[string]any{"type": "integer", "description": "Page number, starting at 1.", "minimum": 1},
			"year":  map[string]any{"type": "integer", "description": "Only return notes added in this year."},
			"month": map[string]any{"type": "integer", "description": "Only return notes added in this month, from 1 to 12.", "minimum": 1, "maximum": 12},
		}),
		scopes: []string{database.ScopeReadNote},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p listNotesParams
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return listNotes(a, user, p)
		},
	},
	{
		Name:        "list_fields",
		Annotations: readOnly,
		Description: "List the note fields in use on the Dnote server, like GET /v3/fields: each key, its values, and how many notes have each value. Use it to learn the keys and values before filtering notes with list_notes or changing them with update_note." + fieldsDoc,
		InputSchema: objSchema(nil, map[string]any{
			"book":  strListProp("Only count notes in these books, by name."),
			"where": whereProp,
		}),
		scopes: []string{database.ScopeReadNote},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p listFieldsParams
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return listFields(a, user, p)
		},
	},
	{
		Name:        "get_note",
		Annotations: readOnly,
		Description: "Get a note on the Dnote server, like GET /v3/notes/{uuid}.",
		InputSchema: objSchema([]string{"uuid"}, map[string]any{"uuid": strProp("The note UUID.")}),
		scopes:      []string{database.ScopeReadNote},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p getNoteParams
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return getNote(a, user, p)
		},
	},
	{
		Name:        "create_note",
		Annotations: addsData,
		Description: "Create a note in a book on the Dnote server, like POST /v3/notes. Get the book UUID from list_books, or create the book with create_book." + fieldsDoc,
		InputSchema: objSchema([]string{"book_uuid", "content"}, map[string]any{
			"book_uuid": strProp("The book UUID."),
			"content":   strProp("The note content, in Markdown."),
			"fields":    fieldValuesProp("The note's fields, such as {\"status\": \"inbox\", \"tags\": [\"bgp\"]}."),
		}),
		scopes: []string{database.ScopeAddNote},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p createNotePayload
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			p.Client = "mcp"
			return createNote(a, user, p)
		},
	},
	{
		Name:        "update_note",
		Annotations: changesData,
		Description: "Update a note on the Dnote server, like PATCH /v3/notes/{uuid}. Replaces the content, moves the note to another book, changes fields, or any of these. Fields not named are left as they are, so prefer changing fields to rewriting the content to record status." + fieldsDoc,
		InputSchema: objSchema([]string{"uuid"}, map[string]any{
			"uuid":      strProp("The note UUID."),
			"content":   strProp("The new note content, in Markdown."),
			"book_uuid": strProp("The UUID of the book to move the note to."),
			"fields":    fieldValuesProp("Fields to set, replacing their values. null removes a field. Example: {\"status\": \"done\", \"owner\": null}."),
			"add":       fieldItemsProp("Items to add to list fields, which are created if missing. Example: {\"tags\": [\"bgp\"]}."),
			"remove":    fieldItemsProp("Items to remove from list fields. Removing the last item removes the field. Example: {\"tags\": [\"old\"]}."),
		}),
		scopes: []string{database.ScopeEditNote},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p updateNotePayload
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return updateNote(a, user, p)
		},
	},
	{
		Name:        "delete_note",
		Annotations: changesData,
		Description: "Delete a note on the Dnote server, like DELETE /v3/notes/{uuid}.",
		InputSchema: objSchema([]string{"uuid"}, map[string]any{"uuid": strProp("The note UUID.")}),
		scopes:      []string{database.ScopeRemoveNote},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p deleteNoteParams
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return deleteNote(a, user, p)
		},
	},
	{
		Name:        "update_book",
		Annotations: changesData,
		Description: "Rename a book on the Dnote server, like PATCH /v3/books/{uuid}. The name cannot contain spaces or be only numbers.",
		InputSchema: objSchema([]string{"uuid", "name"}, map[string]any{
			"uuid": strProp("The book UUID."),
			"name": strProp("The new book name."),
		}),
		scopes: []string{database.ScopeEditBook},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p updateBookPayload
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return updateBook(a, user, p)
		},
	},
	{
		Name:        "delete_book",
		Annotations: changesData,
		Description: "Delete a book and all its notes on the Dnote server, like DELETE /v3/books/{uuid}.",
		InputSchema: objSchema([]string{"uuid"}, map[string]any{"uuid": strProp("The book UUID.")}),
		scopes:      []string{database.ScopeRemoveBook, database.ScopeRemoveNote},
		run: func(a *app.App, user database.User, args json.RawMessage) (any, error) {
			var p deleteBookParams
			if err := decodeArgs(args, &p); err != nil {
				return nil, err
			}
			return deleteBook(a, user, p)
		},
	},
}

// Get rejects GET requests, because the server does not stream messages.
func (m *MCP) Get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Allow", "POST")
	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}

// Handle handles a JSON-RPC message from an MCP client.
func (m *MCP) Handle(w http.ResponseWriter, r *http.Request) {
	if !validMCPOrigin(r) {
		http.Error(w, "Origin not allowed", http.StatusForbidden)
		return
	}
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !slices.Contains(mcpProtocolVersions, v) {
		http.Error(w, "Unsupported MCP protocol version: "+v, http.StatusBadRequest)
		return
	}

	user, token, ok, err := mw.AuthWithAPIToken(m.app.DB, r)
	if err != nil {
		mw.DoError(w, "authenticating with API token", err, http.StatusInternalServerError)
		return
	}
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="dnote"`)
		http.Error(w, "An API token is required", http.StatusUnauthorized)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, mcpMaxBodySize+1))
	if err != nil {
		http.Error(w, "Failed to read the request", http.StatusBadRequest)
		return
	}
	if len(body) > mcpMaxBodySize {
		http.Error(w, "Request is too large", http.StatusRequestEntityTooLarge)
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeRPC(w, rpcResponse{ID: json.RawMessage("null"), Error: &rpcError{rpcParseError, "Invalid JSON"}})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeRPC(w, rpcResponse{ID: idOrNull(req.ID), Error: &rpcError{rpcInvalidRequest, "Invalid request"}})
		return
	}

	// Notifications have no ID and get no response.
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	result, rerr := m.dispatch(mcpCall{user: user, token: token}, req)
	writeRPC(w, rpcResponse{ID: req.ID, Result: result, Error: rerr})
}

// validMCPOrigin reports whether the request has no Origin header or comes
// from the server's own host.
func validMCPOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}

	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

func idOrNull(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func writeRPC(w http.ResponseWriter, res rpcResponse) {
	res.JSONRPC = "2.0"
	respondJSON(w, http.StatusOK, res)
}

func (m *MCP) dispatch(c mcpCall, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := mcpProtocolVersions[0]
		if slices.Contains(mcpProtocolVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}

		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "dnote", "version": buildinfo.Version},
			"instructions":    "These tools read and change the user's notes on the Dnote server. If the dnote CLI is available, use these tools only when the user asks about the server, and use the CLI for other dnote requests. Notes belong to books. Search before adding a note to avoid duplicates.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := []mcpTool{}
		for _, t := range mcpTools {
			if c.token.HasScopes(t.scopes...) {
				tools = append(tools, t)
			}
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		return m.callTool(c, req.Params)
	default:
		return nil, &rpcError{rpcMethodNotFound, "Method not found: " + req.Method}
	}
}

func (m *MCP) callTool(c mcpCall, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{rpcInvalidParams, "Invalid params"}
	}

	idx := slices.IndexFunc(mcpTools, func(t mcpTool) bool { return t.Name == p.Name })
	if idx == -1 {
		return nil, &rpcError{rpcInvalidParams, "Unknown tool: " + p.Name}
	}
	tool := mcpTools[idx]

	if !c.token.HasScopes(tool.scopes...) {
		return toolResult("This token needs these permissions: "+strings.Join(tool.scopes, ", "), true), nil
	}
	if len(p.Arguments) == 0 {
		p.Arguments = json.RawMessage("{}")
	}

	res, err := tool.run(m.app, c.user, p.Arguments)
	if err != nil {
		return toolResult(toolErrorText(tool.Name, err), true), nil
	}

	text, err := json.Marshal(res)
	if err != nil {
		log.ErrorWrap(err, "marshaling MCP tool result "+tool.Name)
		return toolResult("Something went wrong", true), nil
	}

	return toolResult(string(text), false), nil
}

// toolErrorText returns the message for a failed tool call, which is the
// same as the API's.
func toolErrorText(tool string, err error) string {
	if te, ok := errors.AsType[toolError](err); ok {
		return string(te)
	}

	log.ErrorWrap(err, "running MCP tool "+tool)
	return errorText(err)
}

func toolResult(text string, isError bool) map[string]any {
	if utf8.RuneCountInString(text) > mcpMaxResultRunes {
		text = string([]rune(text)[:mcpMaxResultRunes]) + "\n\n[Truncated]"
	}

	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func decodeArgs(args json.RawMessage, dst any) error {
	if err := json.Unmarshal(args, dst); err != nil {
		return toolError("Invalid arguments: " + err.Error())
	}
	return nil
}
