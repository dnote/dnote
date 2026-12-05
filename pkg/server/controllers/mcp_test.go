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
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/presenters"
	"github.com/dnote/dnote/pkg/server/testutils"
)

type mcpTestResponse struct {
	Result struct {
		ProtocolVersion string `json:"protocolVersion"`
		Tools           []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"tools"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *rpcError `json:"error"`
}

func mcpDo(t *testing.T, endpoint, token, method, params string) mcpTestResponse {
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)
	res := doWithToken(t, endpoint, "POST", "/api/mcp", body, token)
	assert.StatusCodeEquals(t, res, http.StatusOK, "")

	var ret mcpTestResponse
	if err := json.NewDecoder(res.Body).Decode(&ret); err != nil {
		t.Fatal(err)
	}
	return ret
}

func mcpCallTool(t *testing.T, endpoint, token, name, args string) (string, bool) {
	res := mcpDo(t, endpoint, token, "tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args))
	if res.Error != nil {
		t.Fatalf("rpc error: %s", res.Error.Message)
	}
	return res.Result.Content[0].Text, res.Result.IsError
}

func TestMCPAuth(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
	session := testutils.SetupSession(a.DB, user)

	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`

	res := testutils.HTTPDo(t, testutils.MakeReq(endpoint(), "POST", "/api/mcp", body))
	assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "without credentials")
	assert.Equal(t, res.Header.Get("WWW-Authenticate") != "", true, "WWW-Authenticate header")

	res = doWithToken(t, endpoint(), "POST", "/api/mcp", body, session.Key)
	assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "with session key")
}

func TestMCPInitialize(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	f := setupTokenData(t, a.DB, "alice@test.com")
	_, token, err := a.CreateAPIToken(f.user.ID, "claude", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "creating token")

	res := mcpDo(t, endpoint(), token, "initialize", `{"protocolVersion":"2025-06-18"}`)
	assert.Equal(t, res.Result.ProtocolVersion, "2025-06-18", "known version")

	res = mcpDo(t, endpoint(), token, "initialize", `{"protocolVersion":"1999-01-01"}`)
	assert.Equal(t, res.Result.ProtocolVersion, mcpProtocolVersions[0], "unknown version")

	req := testutils.MakeReq(endpoint(), "POST", "/api/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	req.Header.Set("Authorization", "Bearer "+token)
	assert.StatusCodeEquals(t, testutils.HTTPDo(t, req), http.StatusAccepted, "notification")

	res = mcpDo(t, endpoint(), token, "nope", `{}`)
	assert.Equal(t, res.Error.Code, rpcMethodNotFound, "unknown method")
}

func TestMCPToolsList(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	f := setupTokenData(t, a.DB, "alice@test.com")
	_, token, err := a.CreateAPIToken(f.user.ID, "claude", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "creating token")

	res := mcpDo(t, endpoint(), token, "tools/list", `{}`)
	var names []string
	for _, tool := range res.Result.Tools {
		names = append(names, tool.Name)
	}
	assert.DeepEqual(t, names, []string{"list_notes", "get_note"}, "tools")
}

// mcpCallJSON calls a tool that should succeed and decodes its result.
func mcpCallJSON(t *testing.T, endpoint, token, name, args string, dst any) {
	t.Helper()
	text, isErr := mcpCallTool(t, endpoint, token, name, args)
	if isErr {
		t.Fatalf("%s failed: %s", name, text)
	}
	if err := json.Unmarshal([]byte(text), dst); err != nil {
		t.Fatalf("decoding %s result %q: %v", name, text, err)
	}
}

func TestMCPTools(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	alice := setupTokenData(t, a.DB, "alice@test.com")
	bob := setupTokenData(t, a.DB, "bob@test.com")
	_, token, err := a.CreateAPIToken(alice.user.ID, "claude", database.APITokenScopes, 0, "")
	assert.Equal(t, err, nil, "creating token")

	var books []presenters.Book
	mcpCallJSON(t, endpoint(), token, "list_books", `{}`, &books)
	assert.Equal(t, len(books), 1, "list_books count")
	assert.Equal(t, books[0].UUID, alice.bookUUID, "list_books uuid")

	var got presenters.Note
	mcpCallJSON(t, endpoint(), token, "get_note", fmt.Sprintf(`{"uuid":%q}`, alice.noteUUID), &got)
	assert.Equal(t, strings.Contains(got.Body, "note of alice@test.com"), true, "get_note content")

	text, isErr := mcpCallTool(t, endpoint(), token, "get_note", fmt.Sprintf(`{"uuid":%q}`, bob.noteUUID))
	assert.Equal(t, isErr, true, "get_note of another user")
	assert.Equal(t, text, "not found", "get_note of another user message")

	var book CreateBookResp
	mcpCallJSON(t, endpoint(), token, "create_book", `{"name":"ideas"}`, &book)
	assert.Equal(t, book.Book.Label, "ideas", "create_book label")

	text, isErr = mcpCallTool(t, endpoint(), token, "create_book", `{"name":"meeting notes"}`)
	assert.Equal(t, isErr, true, "create_book with an invalid name")
	assert.Equal(t, text, "The book name cannot contain spaces", "create_book invalid name message")

	var added CreateNoteResp
	mcpCallJSON(t, endpoint(), token, "create_note", fmt.Sprintf(`{"book_uuid":%q,"content":"a café on the moon"}`, book.Book.UUID), &added)
	var note database.Note
	testutils.MustExec(t, a.DB.Where("uuid = ?", added.Result.UUID).First(&note), "finding new note")
	assert.Equal(t, note.Body, "a café on the moon", "new note body")
	assert.Equal(t, note.BookUUID, book.Book.UUID, "new note book")
	assert.Equal(t, note.Client, "mcp", "new note client")

	before := snapshot(t, a.DB)
	_, isErr = mcpCallTool(t, endpoint(), token, "create_note", fmt.Sprintf(`{"book_uuid":%q,"content":"x"}`, bob.bookUUID))
	assert.Equal(t, isErr, true, "create_note to a book of another user")
	assert.Equal(t, snapshot(t, a.DB), before, "data should not change")

	var notes GetNotesResponse
	mcpCallJSON(t, endpoint(), token, "list_notes", `{"q":"Moon café \"x"}`, &notes)
	assert.Equal(t, notes.Total, int64(0), "list_notes needs every word")

	mcpCallJSON(t, endpoint(), token, "list_notes", `{"q":"moon café"}`, &notes)
	assert.Equal(t, notes.Total, int64(1), "list_notes total")
	assert.Equal(t, notes.Notes[0].UUID, note.UUID, "list_notes result")

	mcpCallJSON(t, endpoint(), token, "list_notes", `{"book":["ideas"]}`, &notes)
	assert.Equal(t, notes.Total, int64(1), "list_notes by book")

	var updated updateNoteResp
	mcpCallJSON(t, endpoint(), token, "update_note", fmt.Sprintf(`{"uuid":%q,"content":"edited","book_uuid":%q}`, note.UUID, alice.bookUUID), &updated)
	testutils.MustExec(t, a.DB.First(&note, note.ID), "finding edited note")
	assert.Equal(t, note.Body, "edited", "edited note body")
	assert.Equal(t, note.BookUUID, alice.bookUUID, "edited note book")

	before = snapshot(t, a.DB)
	_, isErr = mcpCallTool(t, endpoint(), token, "update_note", fmt.Sprintf(`{"uuid":%q,"content":"hacked"}`, bob.noteUUID))
	assert.Equal(t, isErr, true, "update_note of another user")
	assert.Equal(t, snapshot(t, a.DB), before, "data should not change")

	var renamed UpdateBookResp
	mcpCallJSON(t, endpoint(), token, "update_book", fmt.Sprintf(`{"uuid":%q,"name":"thoughts"}`, book.Book.UUID), &renamed)
	assert.Equal(t, renamed.Book.Label, "thoughts", "update_book label")

	before = snapshot(t, a.DB)
	_, isErr = mcpCallTool(t, endpoint(), token, "update_book", fmt.Sprintf(`{"uuid":%q,"name":"hacked"}`, bob.bookUUID))
	assert.Equal(t, isErr, true, "update_book of another user")
	assert.Equal(t, snapshot(t, a.DB), before, "data should not change")

	var removed DeleteNoteResp
	mcpCallJSON(t, endpoint(), token, "delete_note", fmt.Sprintf(`{"uuid":%q}`, note.UUID), &removed)
	testutils.MustExec(t, a.DB.First(&note, note.ID), "finding deleted note")
	assert.Equal(t, note.Deleted, true, "deleted note")

	before = snapshot(t, a.DB)
	_, isErr = mcpCallTool(t, endpoint(), token, "delete_note", fmt.Sprintf(`{"uuid":%q}`, bob.noteUUID))
	assert.Equal(t, isErr, true, "delete_note of another user")
	_, isErr = mcpCallTool(t, endpoint(), token, "delete_book", fmt.Sprintf(`{"uuid":%q}`, bob.bookUUID))
	assert.Equal(t, isErr, true, "delete_book of another user")
	assert.Equal(t, snapshot(t, a.DB), before, "data should not change")

	var removedBook deleteBookResp
	mcpCallJSON(t, endpoint(), token, "delete_book", fmt.Sprintf(`{"uuid":%q}`, alice.bookUUID), &removedBook)
	var aliceBook database.Book
	testutils.MustExec(t, a.DB.Where("uuid = ?", alice.bookUUID).First(&aliceBook), "finding deleted book")
	assert.Equal(t, aliceBook.Deleted, true, "deleted book")
	var aliceNote database.Note
	testutils.MustExec(t, a.DB.Where("uuid = ?", alice.noteUUID).First(&aliceNote), "finding note in deleted book")
	assert.Equal(t, aliceNote.Deleted, true, "note in deleted book")
}

func TestMCPToolScopes(t *testing.T) {
	testCases := []struct {
		tool   string
		args   string
		scopes []string
	}{
		{"list_books", `{}`, []string{database.ScopeReadBook}},
		{"list_notes", `{}`, []string{database.ScopeReadNote}},
		{"get_note", `{"uuid":"{noteUUID}"}`, []string{database.ScopeReadNote}},
		{"create_book", `{"name":"new"}`, []string{database.ScopeAddBook}},
		{"create_note", `{"book_uuid":"{bookUUID}","content":"new"}`, []string{database.ScopeAddNote}},
		{"update_note", `{"uuid":"{noteUUID}","content":"edited"}`, []string{database.ScopeEditNote}},
		{"delete_note", `{"uuid":"{noteUUID}"}`, []string{database.ScopeRemoveNote}},
		{"update_book", `{"uuid":"{bookUUID}","name":"renamed"}`, []string{database.ScopeEditBook}},
		{"delete_book", `{"uuid":"{bookUUID}"}`, []string{database.ScopeRemoveBook, database.ScopeRemoveNote}},
	}

	for _, tc := range testCases {
		t.Run(tc.tool+" with exactly its scopes", func(t *testing.T) {
			a, endpoint := setupTokenServer(t)
			f := setupTokenData(t, a.DB, "alice@test.com")
			_, token, err := a.CreateAPIToken(f.user.ID, "claude", tc.scopes, 0, "")
			assert.Equal(t, err, nil, "creating token")

			text, isErr := mcpCallTool(t, endpoint(), token, tc.tool, f.fill(tc.args))
			assert.Equal(t, isErr, false, "error: "+text)
		})

		for _, missing := range tc.scopes {
			t.Run(tc.tool+" without "+missing, func(t *testing.T) {
				a, endpoint := setupTokenServer(t)
				f := setupTokenData(t, a.DB, "alice@test.com")
				_, token, err := a.CreateAPIToken(f.user.ID, "claude", scopesWithout(missing), 0, "")
				assert.Equal(t, err, nil, "creating token")

				before := snapshot(t, a.DB)
				text, isErr := mcpCallTool(t, endpoint(), token, tc.tool, f.fill(tc.args))
				assert.Equal(t, isErr, true, "should fail")
				assert.Equal(t, strings.Contains(text, missing), true, "message should name the scope")
				assert.Equal(t, snapshot(t, a.DB), before, "data should not change")
			})
		}
	}

}

func TestMCPHeaders(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	f := setupTokenData(t, a.DB, "alice@test.com")
	_, token, err := a.CreateAPIToken(f.user.ID, "claude", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "creating token")

	do := func(header, value string) *http.Response {
		req := testutils.MakeReq(endpoint(), "POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(header, value)
		return testutils.HTTPDo(t, req)
	}

	assert.StatusCodeEquals(t, do("Origin", "https://evil.example.com"), http.StatusForbidden, "other origin")
	assert.StatusCodeEquals(t, do("Origin", endpoint()), http.StatusOK, "same origin")
	assert.StatusCodeEquals(t, do("MCP-Protocol-Version", "1999-01-01"), http.StatusBadRequest, "unknown version")
	assert.StatusCodeEquals(t, do("MCP-Protocol-Version", "2025-06-18"), http.StatusOK, "known version")
}

func TestMCPToolAnnotations(t *testing.T) {
	for _, tool := range mcpTools {
		readOnly := tool.Annotations["readOnlyHint"] == true
		writes := slices.ContainsFunc(tool.scopes, func(s string) bool { return !strings.HasPrefix(s, "read:") })
		assert.Equal(t, readOnly, !writes, tool.Name+" readOnlyHint")
	}
}

func TestToolResultTruncates(t *testing.T) {
	text := strings.Repeat("한", mcpMaxResultRunes+10)
	got := toolResult(text, false)["content"].([]map[string]any)[0]["text"].(string)

	assert.Equal(t, utf8.ValidString(got), true, "valid UTF-8")
	assert.Equal(t, strings.HasSuffix(got, "[Truncated]"), true, "truncation marker")
	assert.Equal(t, strings.HasPrefix(got, strings.Repeat("한", mcpMaxResultRunes)), true, "keeps the first runes")
}
