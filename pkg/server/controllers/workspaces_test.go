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
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/presenters"
	"github.com/dnote/dnote/pkg/server/testutils"
	"github.com/dnote/dnote/pkg/types"
)

func decodeBody(t *testing.T, res *http.Response, dst any) {
	t.Helper()
	if err := json.NewDecoder(res.Body).Decode(dst); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
}

// setupWorkspaces creates a user with a token for all workspaces, and a
// workspace named diva.
func setupWorkspaces(t *testing.T) (*app.App, func() string, database.User, database.Workspace, string) {
	a, endpoint := setupTokenServer(t)
	user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
	diva, err := a.CreateWorkspace(user.ID, "diva")
	assert.Equal(t, err, nil, "creating workspace")
	_, token, err := a.CreateAPIToken(user.ID, "all", database.APITokenScopes, 0, "")
	assert.Equal(t, err, nil, "creating token")

	return a, endpoint, user, diva, token
}

func TestWorkspacesAPI(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		_, endpoint, _, diva, token := setupWorkspaces(t)

		res := doWithToken(t, endpoint(), "GET", "/api/v3/workspaces", "", token)
		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		var got types.GetWorkspacesResp
		decodeBody(t, res, &got)

		assert.Equal(t, len(got.Workspaces), 2, "workspace count")
		assert.Equal(t, got.Workspaces[0].Name, "default", "first workspace")
		assert.Equal(t, got.Workspaces[1].Name, "diva", "second workspace")
		assert.Equal(t, got.Workspaces[1].UUID, diva.UUID, "second workspace uuid")
	})

	t.Run("create", func(t *testing.T) {
		a, endpoint, user, _, token := setupWorkspaces(t)

		res := doWithToken(t, endpoint(), "POST", "/api/v3/workspaces", `{"name": "rogg"}`, token)
		assert.StatusCodeEquals(t, res, http.StatusCreated, "")
		var got types.WorkspaceResp
		decodeBody(t, res, &got)
		assert.Equal(t, got.Workspace.Name, "rogg", "name")

		ws, err := a.GetWorkspace(user.ID, got.Workspace.UUID)
		assert.Equal(t, err, nil, "finding workspace")
		assert.Equal(t, ws.Name, "rogg", "saved name")
		assert.Equal(t, ws.MaxUSN, 0, "saved max_usn")
	})

	for _, name := range []string{"diva", "default"} {
		t.Run("create duplicate "+name, func(t *testing.T) {
			_, endpoint, _, _, token := setupWorkspaces(t)

			res := doWithToken(t, endpoint(), "POST", "/api/v3/workspaces", fmt.Sprintf(`{"name": %q}`, name), token)
			assert.StatusCodeEquals(t, res, http.StatusConflict, "")
		})
	}

	for _, name := range []string{"", "Diva", "1diva", "di va", "../x", strings.Repeat("a", 65)} {
		t.Run(fmt.Sprintf("create invalid %q", name), func(t *testing.T) {
			_, endpoint, _, _, token := setupWorkspaces(t)

			res := doWithToken(t, endpoint(), "POST", "/api/v3/workspaces", fmt.Sprintf(`{"name": %q}`, name), token)
			assert.StatusCodeEquals(t, res, http.StatusBadRequest, "")
		})
	}

	t.Run("delete empty", func(t *testing.T) {
		a, endpoint, user, diva, token := setupWorkspaces(t)

		res := doWithToken(t, endpoint(), "DELETE", "/api/v3/workspaces/"+diva.UUID, "", token)
		assert.StatusCodeEquals(t, res, http.StatusOK, "")

		_, err := a.GetWorkspace(user.ID, diva.UUID)
		assert.Equal(t, err, app.ErrWorkspaceNotFound, "workspace should be gone")
	})

	t.Run("delete default", func(t *testing.T) {
		a, endpoint, user, _, token := setupWorkspaces(t)
		def := testutils.DefaultWorkspace(t, a.DB, user)

		res := doWithToken(t, endpoint(), "DELETE", "/api/v3/workspaces/"+def.UUID+"?force=true", "", token)
		assert.StatusCodeEquals(t, res, http.StatusBadRequest, "")
	})

	t.Run("delete unknown", func(t *testing.T) {
		_, endpoint, _, _, token := setupWorkspaces(t)

		res := doWithToken(t, endpoint(), "DELETE", "/api/v3/workspaces/"+testutils.MustUUID(t), "", token)
		assert.StatusCodeEquals(t, res, http.StatusNotFound, "")
	})

	t.Run("delete with books", func(t *testing.T) {
		a, endpoint, user, diva, token := setupWorkspaces(t)
		book, err := a.CreateBook(diva, "js")
		assert.Equal(t, err, nil, "creating book")
		_, err = a.CreateNote(user, diva, book.UUID, "note", nil, nil, "")
		assert.Equal(t, err, nil, "creating note")
		_, agentToken, err := a.CreateAPIToken(user.ID, "agent", database.APITokenScopes, 0, diva.UUID)
		assert.Equal(t, err, nil, "creating token")
		defBook, err := a.CreateBook(testutils.DefaultWorkspace(t, a.DB, user), "js")
		assert.Equal(t, err, nil, "creating book in default")

		res := doWithToken(t, endpoint(), "DELETE", "/api/v3/workspaces/"+diva.UUID, "", token)
		assert.StatusCodeEquals(t, res, http.StatusConflict, "without force")
		_, err = a.GetWorkspace(user.ID, diva.UUID)
		assert.Equal(t, err, nil, "workspace should remain")

		res = doWithToken(t, endpoint(), "DELETE", "/api/v3/workspaces/"+diva.UUID+"?force=true", "", token)
		assert.StatusCodeEquals(t, res, http.StatusOK, "with force")

		var bookCount, noteCount, tokenCount int64
		testutils.MustExec(t, a.DB.Model(&database.Book{}).Count(&bookCount), "counting books")
		testutils.MustExec(t, a.DB.Model(&database.Note{}).Count(&noteCount), "counting notes")
		testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&tokenCount), "counting tokens")
		assert.Equal(t, bookCount, int64(1), "only the default book should remain")
		assert.Equal(t, noteCount, int64(0), "notes should be removed")
		assert.Equal(t, tokenCount, int64(1), "the workspace's token should be removed")

		var remaining database.Book
		testutils.MustExec(t, a.DB.First(&remaining), "finding book")
		assert.Equal(t, remaining.UUID, defBook.UUID, "remaining book")

		res = doWithToken(t, endpoint(), "GET", "/api/v3/notes", "", agentToken)
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "removed workspace's token")
	})

	t.Run("other user's workspace", func(t *testing.T) {
		a, endpoint, _, diva, _ := setupWorkspaces(t)
		bob := testutils.SetupUserData(a.DB, "bob@test.com", "pass1234")
		_, bobToken, err := a.CreateAPIToken(bob.ID, "all", database.APITokenScopes, 0, "")
		assert.Equal(t, err, nil, "creating token")

		res := doWithToken(t, endpoint(), "DELETE", "/api/v3/workspaces/"+diva.UUID+"?force=true", "", bobToken)
		assert.StatusCodeEquals(t, res, http.StatusNotFound, "delete")

		res = doWithToken(t, endpoint(), "GET", "/api/v3/books?workspace="+diva.UUID, "", bobToken)
		assert.StatusCodeEquals(t, res, http.StatusNotFound, "list books")

		res = doWithToken(t, endpoint(), "GET", "/api/v3/sync/state?workspace="+diva.UUID, "", bobToken)
		assert.StatusCodeEquals(t, res, http.StatusNotFound, "sync state")
	})
}

func TestWorkspaceIsolation(t *testing.T) {
	a, endpoint, user, diva, token := setupWorkspaces(t)
	def := testutils.DefaultWorkspace(t, a.DB, user)

	defBook, err := a.CreateBook(def, "js")
	assert.Equal(t, err, nil, "creating default book")
	defNote, err := a.CreateNote(user, def, defBook.UUID, "default note", nil, nil, "")
	assert.Equal(t, err, nil, "creating default note")

	// The same book name can be used in each workspace.
	res := doWithToken(t, endpoint(), "POST", "/api/v3/books?workspace="+diva.UUID, `{"name": "js"}`, token)
	assert.StatusCodeEquals(t, res, http.StatusCreated, "creating diva book")
	var created CreateBookResp
	decodeBody(t, res, &created)
	divaBookUUID := created.Book.UUID

	res = doWithToken(t, endpoint(), "POST", "/api/v3/notes?workspace="+diva.UUID, fmt.Sprintf(`{"book_uuid": %q, "content": "diva note"}`, divaBookUUID), token)
	assert.StatusCodeEquals(t, res, http.StatusCreated, "creating diva note")
	var createdNote CreateNoteResp
	decodeBody(t, res, &createdNote)
	divaNoteUUID := createdNote.Result.UUID

	listBookUUIDs := func(ws string) []string {
		res := doWithToken(t, endpoint(), "GET", "/api/v3/books"+ws, "", token)
		assert.StatusCodeEquals(t, res, http.StatusOK, "listing books")
		var books []presenters.Book
		decodeBody(t, res, &books)
		var ret []string
		for _, b := range books {
			ret = append(ret, b.UUID)
		}
		return ret
	}
	assert.DeepEqual(t, listBookUUIDs(""), []string{defBook.UUID}, "default books")
	assert.DeepEqual(t, listBookUUIDs("?workspace="+def.UUID), []string{defBook.UUID}, "default books by uuid")
	assert.DeepEqual(t, listBookUUIDs("?workspace="+diva.UUID), []string{divaBookUUID}, "diva books")

	res = doWithToken(t, endpoint(), "GET", "/api/v3/notes?q=note", "", token)
	body := getPageBody(t, res)
	assert.Equal(t, strings.Contains(body, defNote.UUID), true, "default search has the default note")
	assert.Equal(t, strings.Contains(body, divaNoteUUID), false, "default search has no diva note")

	res = doWithToken(t, endpoint(), "GET", "/api/v3/notes?book=js&workspace="+diva.UUID, "", token)
	body = getPageBody(t, res)
	assert.Equal(t, strings.Contains(body, divaNoteUUID), true, "diva list has the diva note")
	assert.Equal(t, strings.Contains(body, defNote.UUID), false, "diva list has no default note")

	notFound := []struct {
		method, path, body string
	}{
		{"GET", "/api/v3/notes/" + divaNoteUUID, ""},
		{"GET", "/api/v3/books/" + divaBookUUID, ""},
		{"PATCH", "/api/v3/notes/" + divaNoteUUID, `{"content": "x"}`},
		{"DELETE", "/api/v3/notes/" + divaNoteUUID, ""},
		{"PATCH", "/api/v3/books/" + divaBookUUID, `{"name": "x"}`},
		{"DELETE", "/api/v3/books/" + divaBookUUID, ""},
		{"POST", "/api/v3/notes", fmt.Sprintf(`{"book_uuid": %q, "content": "x"}`, divaBookUUID)},
		// A note can't move to a book in another workspace.
		{"PATCH", "/api/v3/notes/" + defNote.UUID, fmt.Sprintf(`{"book_uuid": %q}`, divaBookUUID)},
		{"GET", "/api/v3/books?workspace=" + testutils.MustUUID(t), ""},
		{"GET", "/api/v3/books?workspace=diva", ""},
	}
	for _, tc := range notFound {
		before := snapshot(t, a.DB)
		res := doWithToken(t, endpoint(), tc.method, tc.path, tc.body, token)
		assert.StatusCodeEquals(t, res, http.StatusNotFound, tc.method+" "+tc.path)
		assert.Equal(t, snapshot(t, a.DB), before, tc.method+" "+tc.path+" should not change data")
	}
}

// TestWorkspaceUSN makes sure that every write path bumps only the counter of
// its own workspace.
func TestWorkspaceUSN(t *testing.T) {
	a, endpoint, user, diva, token := setupWorkspaces(t)
	def := testutils.DefaultWorkspace(t, a.DB, user)
	testutils.SetMaxUSN(t, a.DB, user, 10)

	maxUSNs := func() (int, int) {
		var d, v database.Workspace
		testutils.MustExec(t, a.DB.First(&d, def.ID), "finding default")
		testutils.MustExec(t, a.DB.First(&v, diva.ID), "finding diva")
		return d.MaxUSN, v.MaxUSN
	}

	q := "?workspace=" + diva.UUID
	res := doWithToken(t, endpoint(), "POST", "/api/v3/books"+q, `{"name": "js"}`, token)
	assert.StatusCodeEquals(t, res, http.StatusCreated, "creating book")
	var book CreateBookResp
	decodeBody(t, res, &book)

	res = doWithToken(t, endpoint(), "POST", "/api/v3/notes"+q, fmt.Sprintf(`{"book_uuid": %q, "content": "a"}`, book.Book.UUID), token)
	assert.StatusCodeEquals(t, res, http.StatusCreated, "creating note")
	var note CreateNoteResp
	decodeBody(t, res, &note)

	steps := []struct {
		method, path, body string
	}{
		{"PATCH", "/api/v3/notes/" + note.Result.UUID + q, `{"content": "b"}`},
		{"PATCH", "/api/v3/books/" + book.Book.UUID + q, `{"name": "css"}`},
		{"DELETE", "/api/v3/notes/" + note.Result.UUID + q, ""},
	}
	for _, s := range steps {
		res := doWithToken(t, endpoint(), s.method, s.path, s.body, token)
		assert.StatusCodeEquals(t, res, http.StatusOK, s.method+" "+s.path)
	}
	d, v := maxUSNs()
	assert.Equal(t, d, 10, "default max_usn after API writes")
	assert.Equal(t, v, 5, "diva max_usn after API writes")

	// MCP
	mcpCallJSON(t, endpoint(), token, "create_book", fmt.Sprintf(`{"name": "go", "workspace": %q}`, diva.UUID), &book)
	d, v = maxUSNs()
	assert.Equal(t, d, 10, "default max_usn after MCP write")
	assert.Equal(t, v, 6, "diva max_usn after MCP write")

	// Deleting a book deletes its notes too.
	res = doWithToken(t, endpoint(), "POST", "/api/v3/notes"+q, fmt.Sprintf(`{"book_uuid": %q, "content": "c"}`, book.Book.UUID), token)
	assert.StatusCodeEquals(t, res, http.StatusCreated, "creating note")
	res = doWithToken(t, endpoint(), "DELETE", "/api/v3/books/"+book.Book.UUID+q, "", token)
	assert.StatusCodeEquals(t, res, http.StatusOK, "deleting book")
	d, v = maxUSNs()
	assert.Equal(t, d, 10, "default max_usn after book delete")
	assert.Equal(t, v, 9, "diva max_usn after book delete")

	// Writes in the default workspace leave diva alone.
	res = doWithToken(t, endpoint(), "POST", "/api/v3/books", `{"name": "js"}`, token)
	assert.StatusCodeEquals(t, res, http.StatusCreated, "creating default book")
	d, v = maxUSNs()
	assert.Equal(t, d, 11, "default max_usn after default write")
	assert.Equal(t, v, 9, "diva max_usn after default write")
}

func TestWorkspaceSync(t *testing.T) {
	a, endpoint, user, diva, token := setupWorkspaces(t)
	def := testutils.DefaultWorkspace(t, a.DB, user)

	defBook, err := a.CreateBook(def, "js")
	assert.Equal(t, err, nil, "creating default book")
	_, err = a.CreateNote(user, def, defBook.UUID, "default note", nil, nil, "")
	assert.Equal(t, err, nil, "creating default note")
	divaBook, err := a.CreateBook(diva, "js")
	assert.Equal(t, err, nil, "creating diva book")
	divaNote, err := a.CreateNote(user, diva, divaBook.UUID, "diva note", nil, nil, "")
	assert.Equal(t, err, nil, "creating diva note")
	_, err = a.CreateBook(diva, "go")
	assert.Equal(t, err, nil, "creating diva book")

	getState := func(q string) types.GetSyncStateResp {
		res := doWithToken(t, endpoint(), "GET", "/api/v3/sync/state"+q, "", token)
		assert.StatusCodeEquals(t, res, http.StatusOK, "sync state")
		var ret types.GetSyncStateResp
		decodeBody(t, res, &ret)
		return ret
	}
	getFragment := func(q string) types.SyncFragment {
		res := doWithToken(t, endpoint(), "GET", "/api/v3/sync/fragment"+q, "", token)
		assert.StatusCodeEquals(t, res, http.StatusOK, "sync fragment")
		var ret types.GetSyncFragmentResp
		decodeBody(t, res, &ret)
		return ret.Fragment
	}

	state := getState("")
	assert.Equal(t, state.MaxUSN, 2, "default max_usn")
	assert.DeepEqual(t, state.Features, []string{types.FeatureWorkspaces}, "features")
	state = getState("?workspace=" + diva.UUID)
	assert.Equal(t, state.MaxUSN, 3, "diva max_usn")
	assert.Equal(t, state.FullSyncBefore != 0, true, "diva full_sync_before")

	frag := getFragment("")
	assert.Equal(t, len(frag.Books), 1, "default fragment books")
	assert.Equal(t, frag.Books[0].UUID, defBook.UUID, "default fragment book")
	assert.Equal(t, len(frag.Notes), 1, "default fragment notes")
	assert.Equal(t, frag.UserMaxUSN, 2, "default fragment max_usn")

	frag = getFragment("?workspace=" + diva.UUID)
	assert.Equal(t, len(frag.Books), 2, "diva fragment books")
	assert.Equal(t, len(frag.Notes), 1, "diva fragment notes")
	assert.Equal(t, frag.Notes[0].UUID, divaNote.UUID, "diva fragment note")
	assert.Equal(t, frag.FragMaxUSN, 3, "diva fragment frag_max_usn")
	assert.Equal(t, frag.UserMaxUSN, 3, "diva fragment max_usn")

	frag = getFragment("?after_usn=1&workspace=" + diva.UUID)
	assert.Equal(t, len(frag.Books), 1, "diva fragment after 1 books")
	assert.Equal(t, len(frag.Notes), 1, "diva fragment after 1 notes")
}

func TestMCPWorkspaces(t *testing.T) {
	a, endpoint, user, diva, token := setupWorkspaces(t)
	divaBook, err := a.CreateBook(diva, "diva-book")
	assert.Equal(t, err, nil, "creating diva book")
	_, err = a.CreateBook(testutils.DefaultWorkspace(t, a.DB, user), "default-book")
	assert.Equal(t, err, nil, "creating default book")

	var workspaces types.GetWorkspacesResp
	mcpCallJSON(t, endpoint(), token, "list_workspaces", `{}`, &workspaces)
	assert.Equal(t, len(workspaces.Workspaces), 2, "list_workspaces")

	var books []presenters.Book
	mcpCallJSON(t, endpoint(), token, "list_books", `{}`, &books)
	assert.Equal(t, len(books), 1, "default books")
	assert.Equal(t, books[0].Label, "default-book", "default book")

	mcpCallJSON(t, endpoint(), token, "list_books", fmt.Sprintf(`{"workspace": %q}`, diva.UUID), &books)
	assert.Equal(t, len(books), 1, "diva books")
	assert.Equal(t, books[0].UUID, divaBook.UUID, "diva book")

	text, isErr := mcpCallTool(t, endpoint(), token, "list_books", fmt.Sprintf(`{"workspace": %q}`, testutils.MustUUID(t)))
	assert.Equal(t, isErr, true, "unknown workspace")
	assert.Equal(t, text, "workspace not found", "unknown workspace message")

	// A token limited to diva works there without naming it, and nowhere else.
	_, agentToken, err := a.CreateAPIToken(user.ID, "agent", database.APITokenScopes, 0, diva.UUID)
	assert.Equal(t, err, nil, "creating token")

	mcpCallJSON(t, endpoint(), agentToken, "list_books", `{}`, &books)
	assert.Equal(t, len(books), 1, "agent books")
	assert.Equal(t, books[0].UUID, divaBook.UUID, "agent book")

	def := testutils.DefaultWorkspace(t, a.DB, user)
	text, isErr = mcpCallTool(t, endpoint(), agentToken, "list_books", fmt.Sprintf(`{"workspace": %q}`, def.UUID))
	assert.Equal(t, isErr, true, "agent in default")
	assert.Equal(t, text, string(app.ErrWorkspaceToken), "agent in default message")

	_, isErr = mcpCallTool(t, endpoint(), agentToken, "list_workspaces", `{}`)
	assert.Equal(t, isErr, true, "agent listing workspaces")

	res := mcpDo(t, endpoint(), token, "tools/list", `{}`)
	for _, tool := range res.Result.Tools {
		props := tool.InputSchema["properties"].(map[string]any)
		_, ok := props["workspace"]
		assert.Equal(t, ok, tool.Name != "list_workspaces", tool.Name+" workspace argument")
	}
}
