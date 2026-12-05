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
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"gorm.io/gorm"
)

// scopeTestCase is an API route and the scopes it needs.
type scopeTestCase struct {
	method string
	path   string
	body   string
	scopes []string
	// writes is whether a successful request changes data.
	writes bool
}

var scopeTestCases = []scopeTestCase{
	{"GET", "/v3/notes", "", []string{database.ScopeReadNote}, false},
	{"GET", "/v3/notes/{noteUUID}", "", []string{database.ScopeReadNote}, false},
	{"POST", "/v3/notes", `{"book_uuid": "{bookUUID}", "content": "new"}`, []string{database.ScopeAddNote}, true},
	{"PATCH", "/v3/notes/{noteUUID}", `{"content": "edited"}`, []string{database.ScopeEditNote}, true},
	{"DELETE", "/v3/notes/{noteUUID}", "", []string{database.ScopeRemoveNote}, true},
	{"GET", "/v3/books", "", []string{database.ScopeReadBook}, false},
	{"GET", "/v3/books/{bookUUID}", "", []string{database.ScopeReadBook}, false},
	{"POST", "/v3/books", `{"name": "new"}`, []string{database.ScopeAddBook}, true},
	{"PATCH", "/v3/books/{bookUUID}", `{"name": "renamed"}`, []string{database.ScopeEditBook}, true},
	{"DELETE", "/v3/books/{bookUUID}", "", []string{database.ScopeRemoveBook, database.ScopeRemoveNote}, true},
	{"GET", "/v3/sync/state", "", []string{database.ScopeReadNote, database.ScopeReadBook}, false},
	{"GET", "/v3/sync/fragment", "", []string{database.ScopeReadNote, database.ScopeReadBook}, false},
	{"GET", "/v3/workspaces", "", []string{database.ScopeReadBook}, false},
	{"POST", "/v3/workspaces", `{"name": "new"}`, []string{database.ScopeAddBook}, true},
	{"DELETE", "/v3/workspaces/{workspaceUUID}", "", []string{database.ScopeRemoveBook, database.ScopeRemoveNote}, true},
}

// apiRoutesWithoutAuth are API routes that do not authenticate.
var apiRoutesWithoutAuth = []string{
	"POST /v3/signin",
	"POST /v3/signout",
	"OPTIONS /v3/signout",
	"OPTIONS /v3/notes",
	"OPTIONS /v3/books",
	// MCP checks scopes for each tool. See mcp_test.go.
	"POST /mcp",
	"GET /mcp",
}

type tokenFixture struct {
	user     database.User
	bookUUID string
	noteUUID string
	// workspace is an empty workspace besides the default one.
	workspace database.Workspace
}

// setupTokenData creates a user with a book that has a note, and an empty
// workspace.
func setupTokenData(t *testing.T, db *gorm.DB, email string) tokenFixture {
	user := testutils.SetupUserData(db, email, "pass1234")
	b := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "js-" + email, USN: 1}
	testutils.MustExec(t, db.Save(&b), "preparing book")
	n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: b.UUID, Body: "note of " + email, USN: 2}
	testutils.MustExec(t, db.Save(&n), "preparing note")
	testutils.SetMaxUSN(t, db, user, 2)
	ws := database.Workspace{UUID: testutils.MustUUID(t), UserID: user.ID, Name: "extra"}
	testutils.MustExec(t, db.Save(&ws), "preparing workspace")

	return tokenFixture{user: user, bookUUID: b.UUID, noteUUID: n.UUID, workspace: ws}
}

func (f tokenFixture) fill(s string) string {
	return strings.NewReplacer("{bookUUID}", f.bookUUID, "{noteUUID}", f.noteUUID, "{workspaceUUID}", f.workspace.UUID).Replace(s)
}

// snapshot returns every workspace, book and note, so tests can tell whether
// a request changed data.
func snapshot(t *testing.T, db *gorm.DB) string {
	var workspaces []database.Workspace
	testutils.MustExec(t, db.Find(&workspaces), "finding workspaces")
	var books []database.Book
	testutils.MustExec(t, db.Find(&books), "finding books")
	var notes []database.Note
	testutils.MustExec(t, db.Find(&notes), "finding notes")

	var rows []string
	for _, ws := range workspaces {
		rows = append(rows, fmt.Sprintf("workspace %s %d %s %d", ws.UUID, ws.UserID, ws.Name, ws.MaxUSN))
	}
	for _, b := range books {
		rows = append(rows, fmt.Sprintf("book %s %d %d %s %t", b.UUID, b.UserID, b.WorkspaceID, b.Label, b.Deleted))
	}
	for _, n := range notes {
		rows = append(rows, fmt.Sprintf("note %s %d %s %s %t", n.UUID, n.UserID, n.BookUUID, n.Body, n.Deleted))
	}
	sort.Strings(rows)

	return strings.Join(rows, "\n")
}

// scopesWithout returns every scope except the given one.
func scopesWithout(scope string) []string {
	var ret []string
	for _, s := range database.APITokenScopes {
		if s != scope {
			ret = append(ret, s)
		}
	}

	return ret
}

func TestAPITokenScopes(t *testing.T) {
	for _, tc := range scopeTestCases {
		name := tc.method + " " + tc.path

		t.Run(name+" with exactly its scopes", func(t *testing.T) {
			a, endpoint := setupTokenServer(t)
			f := setupTokenData(t, a.DB, "alice@test.com")
			_, value, err := a.CreateAPIToken(f.user.ID, "script", tc.scopes, 0, "")
			assert.Equal(t, err, nil, "creating token")

			before := snapshot(t, a.DB)
			res := doWithToken(t, endpoint(), tc.method, "/api"+f.fill(tc.path), f.fill(tc.body), value)
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				t.Fatalf("status code %d: %s", res.StatusCode, getPageBody(t, res))
			}
			assert.Equal(t, snapshot(t, a.DB) != before, tc.writes, "data change mismatch")
		})

		for _, missing := range tc.scopes {
			t.Run(name+" without "+missing, func(t *testing.T) {
				a, endpoint := setupTokenServer(t)
				f := setupTokenData(t, a.DB, "alice@test.com")
				_, value, err := a.CreateAPIToken(f.user.ID, "script", scopesWithout(missing), 0, "")
				assert.Equal(t, err, nil, "creating token")

				before := snapshot(t, a.DB)
				res := doWithToken(t, endpoint(), tc.method, "/api"+f.fill(tc.path), f.fill(tc.body), value)
				assert.StatusCodeEquals(t, res, http.StatusForbidden, "")
				assert.Equal(t, strings.Contains(getPageBody(t, res), missing), true, "message should name the scope")
				assert.Equal(t, snapshot(t, a.DB), before, "data should not change")
			})
		}
	}
}

// TestAPIRoutesHaveScopeTests makes sure every API route is in scopeTestCases,
// so that a new route cannot be added without testing its scopes.
func TestAPIRoutesHaveScopeTests(t *testing.T) {
	a := app.NewTest()
	a.DB = testutils.InitMemoryDB(t)
	routes := NewAPIRoutes(&a, New(&a))

	var tested []string
	for _, tc := range scopeTestCases {
		tested = append(tested, tc.method+" "+tc.path)
	}

	var registered []string
	for _, r := range routes {
		key := r.Method + " " + r.Pattern
		registered = append(registered, key)

		if slices.Contains(apiRoutesWithoutAuth, key) {
			continue
		}
		if !slices.Contains(tested, key) {
			t.Errorf("%s has no scope test. Add it to scopeTestCases.", key)
		}
	}

	for _, key := range append(tested, apiRoutesWithoutAuth...) {
		if !slices.Contains(registered, key) {
			t.Errorf("%s is tested but not registered", key)
		}
	}
}

func TestAPITokenOtherUsersData(t *testing.T) {
	setup := func(t *testing.T) (*app.App, func() string, tokenFixture, tokenFixture, string) {
		a, endpoint := setupTokenServer(t)
		alice := setupTokenData(t, a.DB, "alice@test.com")
		bob := setupTokenData(t, a.DB, "bob@test.com")
		_, value, err := a.CreateAPIToken(alice.user.ID, "all", database.APITokenScopes, 0, "")
		assert.Equal(t, err, nil, "creating token")

		return a, endpoint, alice, bob, value
	}

	for _, tc := range scopeTestCases {
		// Only requests that name another user's book or note
		if !strings.Contains(tc.path+tc.body, "UUID}") {
			continue
		}

		t.Run(tc.method+" "+tc.path+" of another user", func(t *testing.T) {
			a, endpoint, _, bob, value := setup(t)

			before := snapshot(t, a.DB)
			res := doWithToken(t, endpoint(), tc.method, "/api"+bob.fill(tc.path), bob.fill(tc.body), value)
			if res.StatusCode < 400 {
				t.Fatalf("status code %d, want an error: %s", res.StatusCode, getPageBody(t, res))
			}
			assert.Equal(t, snapshot(t, a.DB), before, "data should not change")
		})
	}

	for _, path := range []string{"/api/v3/notes", "/api/v3/books", "/api/v3/sync/fragment"} {
		t.Run("GET "+path+" lists only own data", func(t *testing.T) {
			_, endpoint, alice, bob, value := setup(t)

			res := doWithToken(t, endpoint(), "GET", path, "", value)
			assert.StatusCodeEquals(t, res, http.StatusOK, "")
			body := getPageBody(t, res)

			own := alice.bookUUID
			if path == "/api/v3/notes" {
				own = alice.noteUUID
			}
			assert.Equal(t, strings.Contains(body, own), true, "own data should be listed")
			assert.Equal(t, strings.Contains(body, bob.bookUUID), false, "other user's book should not be listed")
			assert.Equal(t, strings.Contains(body, bob.noteUUID), false, "other user's note should not be listed")
		})
	}
}

// withQuery adds the query parameter to the path.
func withQuery(path, key, value string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}

	return path + sep + key + "=" + url.QueryEscape(value)
}

// TestAPITokenOtherWorkspaces makes sure a token limited to one workspace
// can't reach the books and notes of other workspaces on any route.
func TestAPITokenOtherWorkspaces(t *testing.T) {
	setup := func(t *testing.T) (*app.App, func() string, tokenFixture, string) {
		a, endpoint := setupTokenServer(t)
		f := setupTokenData(t, a.DB, "alice@test.com")
		_, value, err := a.CreateAPIToken(f.user.ID, "agent", database.APITokenScopes, 0, f.workspace.UUID)
		assert.Equal(t, err, nil, "creating token")

		return a, endpoint, f, value
	}

	for _, tc := range scopeTestCases {
		name := tc.method + " " + tc.path

		t.Run(name+" in another workspace", func(t *testing.T) {
			a, endpoint, f, value := setup(t)
			def := testutils.DefaultWorkspace(t, a.DB, f.user)

			before := snapshot(t, a.DB)
			path := withQuery("/api"+f.fill(tc.path), "workspace", def.UUID)
			res := doWithToken(t, endpoint(), tc.method, path, f.fill(tc.body), value)
			assert.StatusCodeEquals(t, res, http.StatusForbidden, "")
			assert.Equal(t, snapshot(t, a.DB), before, "data should not change")
		})

		t.Run(name+" without a workspace", func(t *testing.T) {
			a, endpoint, f, value := setup(t)

			before := snapshot(t, a.DB)
			res := doWithToken(t, endpoint(), tc.method, "/api"+f.fill(tc.path), f.fill(tc.body), value)
			body := getPageBody(t, res)

			if strings.HasPrefix(tc.path, "/v3/workspaces") {
				assert.StatusCodeEquals(t, res, http.StatusForbidden, "")
				assert.Equal(t, snapshot(t, a.DB), before, "data should not change")
				return
			}

			assert.Equal(t, strings.Contains(body, f.bookUUID), false, "default book should not be reachable")
			assert.Equal(t, strings.Contains(body, f.noteUUID), false, "default note should not be reachable")
			if strings.Contains(tc.path+tc.body, "UUID}") {
				assert.StatusCodeEquals(t, res, http.StatusNotFound, "")
				assert.Equal(t, snapshot(t, a.DB), before, "data should not change")
			}

			var book database.Book
			testutils.MustExec(t, a.DB.Where("uuid = ?", f.bookUUID).First(&book), "finding default book")
			assert.Equal(t, book.Label, "js-alice@test.com", "default book should not change")
			assert.Equal(t, book.Deleted, false, "default book should not be deleted")
		})
	}
}

// TestAPITokenWebRoutes makes sure a token gets no more access to the web app
// than a request with no credentials.
func TestAPITokenWebRoutes(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	f := setupTokenData(t, a.DB, "alice@test.com")
	token, value, err := a.CreateAPIToken(f.user.ID, "all", database.APITokenScopes, 0, "")
	assert.Equal(t, err, nil, "creating token")

	routes := NewWebRoutes(a, New(a))
	if len(routes) == 0 {
		t.Fatal("no web routes")
	}

	for _, r := range routes {
		path := strings.NewReplacer("{token}", "sometoken", "{tokenID}", strconv.Itoa(token.ID)).Replace(r.Pattern)

		t.Run(r.Method+" "+r.Pattern, func(t *testing.T) {
			send := func(withToken bool) (int, string) {
				dat := url.Values{}
				dat.Set("name", "another")
				dat.Set("scopes", database.ScopeReadNote)
				dat.Set("email", "mallory@test.com")
				req := testutils.MakeFormReq(endpoint(), r.Method, path, dat)
				if withToken {
					req.Header.Set("Authorization", "Bearer "+value)
				}

				res := testutils.HTTPDo(t, req)
				return res.StatusCode, res.Header.Get("Location")
			}

			before := snapshot(t, a.DB)
			var tokensBefore, usersBefore int64
			testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&tokensBefore), "counting tokens")
			testutils.MustExec(t, a.DB.Model(&database.User{}).Count(&usersBefore), "counting users")

			guestStatus, guestLocation := send(false)
			tokenStatus, tokenLocation := send(true)

			assert.Equal(t, tokenStatus, guestStatus, "status should match a request without credentials")
			assert.Equal(t, tokenLocation, guestLocation, "redirect should match a request without credentials")

			var tokensAfter, usersAfter int64
			testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&tokensAfter), "counting tokens")
			testutils.MustExec(t, a.DB.Model(&database.User{}).Count(&usersAfter), "counting users")
			assert.Equal(t, tokensAfter, tokensBefore, "tokens should not change")
			assert.Equal(t, snapshot(t, a.DB), before, "data should not change")

			var user database.User
			testutils.MustExec(t, a.DB.First(&user, f.user.ID), "finding user")
			assert.Equal(t, user.Email.String, "alice@test.com", "email should not change")
		})
	}
}

func TestAPITokenCredentials(t *testing.T) {
	setup := func(t *testing.T) (*app.App, func() string, string) {
		a, endpoint := setupTokenServer(t)
		f := setupTokenData(t, a.DB, "alice@test.com")
		_, value, err := a.CreateAPIToken(f.user.ID, "all", database.APITokenScopes, 0, "")
		assert.Equal(t, err, nil, "creating token")

		return a, endpoint, value
	}

	headerCases := []struct {
		name   string
		header func(value string) string
	}{
		{"lowercase scheme", func(v string) string { return "bearer " + v }},
		{"no scheme", func(v string) string { return v }},
		{"extra space", func(v string) string { return "Bearer  " + v }},
		{"trailing data", func(v string) string { return "Bearer " + v + " extra" }},
		{"basic scheme", func(v string) string { return "Basic " + v }},
		{"changed last character", func(v string) string {
			last := "A"
			if strings.HasSuffix(v, "A") {
				last = "B"
			}
			return "Bearer " + v[:len(v)-1] + last
		}},
		{"prefix only", func(v string) string { return "Bearer " + app.APITokenPrefix }},
		{"display prefix only", func(v string) string { return "Bearer " + v[:12] }},
	}

	for _, tc := range headerCases {
		t.Run(tc.name, func(t *testing.T) {
			_, endpoint, value := setup(t)

			req := testutils.MakeReq(endpoint(), "GET", "/api/v3/notes", "")
			req.Header.Set("Authorization", tc.header(value))
			res := testutils.HTTPDo(t, req)
			assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "")
		})
	}

	t.Run("token in the session cookie", func(t *testing.T) {
		_, endpoint, value := setup(t)

		req := testutils.MakeReq(endpoint(), "GET", "/api/v3/notes", "")
		req.AddCookie(&http.Cookie{Name: "id", Value: value})
		res := testutils.HTTPDo(t, req)
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "")
	})

	t.Run("stored token with no scopes", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		f := setupTokenData(t, a.DB, "alice@test.com")
		value := app.APITokenPrefix + "handmade"
		token := database.APIToken{UserID: f.user.ID, Name: "empty", Hash: app.HashAPIToken(value), Prefix: value[:12]}
		testutils.MustExec(t, a.DB.Save(&token), "preparing token")

		for _, tc := range scopeTestCases {
			res := doWithToken(t, endpoint(), tc.method, "/api"+f.fill(tc.path), f.fill(tc.body), value)
			assert.StatusCodeEquals(t, res, http.StatusForbidden, tc.method+" "+tc.path)
		}
	})

	t.Run("stored token with an unknown scope", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		f := setupTokenData(t, a.DB, "alice@test.com")
		value := app.APITokenPrefix + "handmade"
		token := database.APIToken{UserID: f.user.ID, Name: "odd", Hash: app.HashAPIToken(value), Prefix: value[:12], Scopes: "read:notes admin read"}
		testutils.MustExec(t, a.DB.Save(&token), "preparing token")

		res := doWithToken(t, endpoint(), "GET", "/api/v3/notes", "", value)
		assert.StatusCodeEquals(t, res, http.StatusForbidden, "")
	})

	t.Run("expired token", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		f := setupTokenData(t, a.DB, "alice@test.com")
		token, value, err := a.CreateAPIToken(f.user.ID, "all", database.APITokenScopes, 1, "")
		assert.Equal(t, err, nil, "creating token")

		res := doWithToken(t, endpoint(), "GET", "/api/v3/notes", "", value)
		assert.StatusCodeEquals(t, res, http.StatusOK, "before expiring")

		testutils.MustExec(t, a.DB.Model(&token).UpdateColumn("expires_at", time.Now().Add(-time.Second)), "expiring token")

		res = doWithToken(t, endpoint(), "GET", "/api/v3/notes", "", value)
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "after expiring")
	})

	t.Run("token of a removed user", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		f := setupTokenData(t, a.DB, "alice@test.com")
		_, value, err := a.CreateAPIToken(f.user.ID, "all", database.APITokenScopes, 0, "")
		assert.Equal(t, err, nil, "creating token")
		testutils.MustExec(t, a.DB.Unscoped().Delete(&database.User{}, f.user.ID), "deleting user")

		res := doWithToken(t, endpoint(), "GET", "/api/v3/notes", "", value)
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "")
	})

	t.Run("session still has full access", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		f := setupTokenData(t, a.DB, "alice@test.com")

		req := testutils.MakeReq(endpoint(), "POST", "/api/v3/books", `{"name": "new"}`)
		res := testutils.HTTPAuthDo(t, a.DB, req, f.user)
		assert.StatusCodeEquals(t, res, http.StatusCreated, "")
	})
}
