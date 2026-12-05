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

package view

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/clock"
)

// setupFieldsBrowserTest adds fields to the browser test notes: note-1 has a
// status and tags, note-2 has a status, and note-3 in another book has a
// value that needs escaping.
func setupFieldsBrowserTest(t *testing.T) context.DnoteCtx {
	ctx := setupBrowserTest(t)
	ctx.Clock = clock.NewMock()

	database.MustExec(t, "setting fields", ctx.DB, "UPDATE notes SET fields = ? WHERE uuid = ?", `{"status":"ready","tags":["bgp","fsm"]}`, "note-1")
	database.MustExec(t, "setting fields", ctx.DB, "UPDATE notes SET fields = ? WHERE uuid = ?", `{"status":"inbox"}`, "note-2")
	database.MustExec(t, "inserting note 3", ctx.DB, "INSERT INTO notes (uuid, book_uuid, body, added_on, fields) VALUES (?, ?, ?, ?, ?)",
		"note-3", "empty-book-uuid", "third", 1515199945000000000, `{"owner":"<b>me</b>","status":"ready"}`)

	return ctx
}

func TestNotePageChips(t *testing.T) {
	ctx := setupFieldsBrowserTest(t)

	body := page(t, ctx, "/note-1")
	for _, want := range []string{
		`<span class="chip-key">status</span> <a class="chip-value" href="/notes?where=status%3Dready">ready</a>`,
		`<a class="chip-value" href="/notes?where=tags%3Dbgp">bgp</a>`,
		`<a class="chip-value" href="/notes?where=tags%3Dfsm">fsm</a>`,
		// remove buttons: unset for a string, remove an item for a list
		`<input type="hidden" name="op" value="unset"><input type="hidden" name="field" value="status">`,
		`<input type="hidden" name="op" value="remove"><input type="hidden" name="field" value="tags=bgp">`,
		`<form class="field-form" method="post" action="/note-1/fields">`,
	} {
		assert.Equal(t, strings.Contains(body, want), true, "note page should contain "+want)
	}

	// values are escaped
	body = page(t, ctx, "/note-3")
	assert.Equal(t, strings.Contains(body, "<b>me</b>"), false, "a value should be escaped")
	assert.Equal(t, strings.Contains(body, "&lt;b&gt;me&lt;/b&gt;"), true, "a value should be shown")

	// a note without fields has the form but no chips
	database.MustExec(t, "clearing fields", ctx.DB, "UPDATE notes SET fields = '{}' WHERE uuid = 'note-2'")
	body = page(t, ctx, "/note-2")
	assert.Equal(t, strings.Contains(body, `class="chip"`), false, "no chips")
	assert.Equal(t, strings.Contains(body, `class="field-form"`), true, "the form to add fields")
}

func TestBookPageChips(t *testing.T) {
	ctx := setupFieldsBrowserTest(t)

	body := page(t, ctx, "/books/test-book-uuid")
	assert.Equal(t, strings.Contains(body, `href="/notes?where=tags%3Dbgp"`), true, "book page shows chips")
	assert.Equal(t, strings.Contains(body, `class="chip-remove"`), false, "book page doesn't edit fields")
}

func TestNotesWherePage(t *testing.T) {
	ctx := setupFieldsBrowserTest(t)

	body := page(t, ctx, "/notes?where=status%3Dready")
	assert.Equal(t, strings.Contains(body, "Notes where status=ready"), true, "heading")
	assert.Equal(t, strings.Contains(body, `href="/note-1"`), true, "note 1 matches")
	assert.Equal(t, strings.Contains(body, `href="/note-3"`), true, "note 3, in another book, matches")
	assert.Equal(t, strings.Contains(body, `href="/note-2"`), false, "note 2 doesn't match")
	// newest first
	assert.Equal(t, strings.Index(body, `href="/note-3"`) < strings.Index(body, `href="/note-1"`), true, "newest first")

	body = page(t, ctx, "/notes?where=status%3Dready&where=tags%3Dfsm")
	assert.Equal(t, strings.Contains(body, `href="/note-1"`) && !strings.Contains(body, `href="/note-3"`), true, "two conditions")

	body = page(t, ctx, "/notes?where=status%3Ddone")
	assert.Equal(t, strings.Contains(body, "No notes"), true, "no match")

	for _, bad := range []string{"/notes", "/notes?where=Bad"} {
		code, _ := get(t, ctx, bad)
		assert.Equal(t, code, http.StatusBadRequest, bad)
	}
}

func TestFieldsPage(t *testing.T) {
	ctx := setupFieldsBrowserTest(t)

	body := page(t, ctx, "/fields")
	assert.Equal(t, strings.Contains(body, `<dt>status</dt><dd><a class="chip-value" href="/notes?where=status%3Dready">ready</a> <span class="muted">2</span> <a class="chip-value" href="/notes?where=status%3Dinbox">inbox</a> <span class="muted">1</span>`), true, "values by count")
	assert.Equal(t, strings.Contains(page(t, ctx, "/"), `<a href="/fields">Fields</a>`), true, "books page links to fields")

	database.MustExec(t, "clearing fields", ctx.DB, "UPDATE notes SET fields = '{}'")
	assert.Equal(t, strings.Contains(page(t, ctx, "/fields"), "No notes have fields"), true, "no fields")
}

// fieldsServer serves the browser for ctx, and returns it with the token of
// the note page of note-1.
func fieldsServer(t *testing.T, ctx context.DnoteCtx) (*httptest.Server, string) {
	srv := httptest.NewServer(newHandler(ctx))
	t.Cleanup(srv.Close)

	res, err := http.Get(srv.URL + "/note-1")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}

	m := regexp.MustCompile(`name="token" value="([0-9a-f]+)"`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no token on the note page")
	}

	return srv, string(m[1])
}

// postFields posts a field form, without following the redirect.
func postFields(t *testing.T, srv *httptest.Server, uuid string, form url.Values, header http.Header) *http.Response {
	t.Helper()

	req, err := http.NewRequest("POST", srv.URL+"/"+uuid+"/fields", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range header {
		req.Header[k] = v
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	return res
}

func noteFieldsAndDirty(t *testing.T, ctx context.DnoteCtx, uuid string) (string, bool) {
	t.Helper()
	var f string
	var dirty bool
	database.MustScan(t, "reading fields", ctx.DB.QueryRow("SELECT fields, dirty FROM notes WHERE uuid = ?", uuid), &f, &dirty)
	return f, dirty
}

func TestChangeFields(t *testing.T) {
	ctx := setupFieldsBrowserTest(t)
	srv, token := fieldsServer(t, ctx)

	steps := []struct {
		op, field string
		want      string
	}{
		{"set", "status=done", `{"status":"done","tags":["bgp","fsm"]}`},
		{"add", " tags=rib ", `{"status":"done","tags":["bgp","fsm","rib"]}`},
		{"remove", "tags=fsm", `{"status":"done","tags":["bgp","rib"]}`},
		{"unset", "status", `{"tags":["bgp","rib"]}`},
		{"set", "url=https://a.b/?c=d", `{"tags":["bgp","rib"],"url":"https://a.b/?c=d"}`},
	}
	for _, s := range steps {
		res := postFields(t, srv, "note-1", url.Values{"token": {token}, "op": {s.op}, "field": {s.field}}, nil)
		assert.Equal(t, res.StatusCode, http.StatusSeeOther, s.op+" "+s.field)
		assert.Equal(t, res.Header.Get("Location"), "/note-1", "redirects to the note")

		got, dirty := noteFieldsAndDirty(t, ctx, "note-1")
		assert.Equal(t, got, s.want, s.op+" "+s.field)
		assert.Equal(t, dirty, true, "a changed note is dirty")
	}
}

func TestChangeFieldsRefused(t *testing.T) {
	ctx := setupFieldsBrowserTest(t)
	srv, token := fieldsServer(t, ctx)
	before, _ := noteFieldsAndDirty(t, ctx, "note-1")

	form := func(op, field string) url.Values {
		return url.Values{"token": {token}, "op": {op}, "field": {field}}
	}
	cases := []struct {
		name   string
		uuid   string
		form   url.Values
		header http.Header
		code   int
	}{
		{"no token", "note-1", url.Values{"op": {"set"}, "field": {"a=b"}}, nil, http.StatusForbidden},
		{"wrong token", "note-1", url.Values{"token": {strings.Repeat("0", 64)}, "op": {"set"}, "field": {"a=b"}}, nil, http.StatusForbidden},
		{"another site", "note-1", form("set", "a=b"), http.Header{"Origin": {"http://evil.example"}}, http.StatusForbidden},
		{"another site, fetch metadata", "note-1", form("set", "a=b"), http.Header{"Sec-Fetch-Site": {"cross-site"}}, http.StatusForbidden},
		{"add to a string", "note-1", form("add", "status=x"), nil, http.StatusBadRequest},
		{"invalid key", "note-1", form("set", "Bad=x"), nil, http.StatusBadRequest},
		{"not key=value", "note-1", form("set", "novalue"), nil, http.StatusBadRequest},
		{"unknown op", "note-1", form("drop", "a=b"), nil, http.StatusBadRequest},
		{"unknown note", "nope", form("set", "a=b"), nil, http.StatusNotFound},
	}
	for _, tc := range cases {
		res := postFields(t, srv, tc.uuid, tc.form, tc.header)
		assert.Equal(t, res.StatusCode, tc.code, tc.name)
	}

	after, _ := noteFieldsAndDirty(t, ctx, "note-1")
	assert.Equal(t, after, before, "refused changes change nothing")

	// a token is only good for the server that made it
	other := httptest.NewServer(newHandler(ctx))
	defer other.Close()
	res := postFields(t, other, "note-1", form("set", "a=b"), nil)
	assert.Equal(t, res.StatusCode, http.StatusForbidden, "token of another server")

	// the same origin is accepted
	res = postFields(t, srv, "note-1", form("set", "a=b"), http.Header{"Origin": {srv.URL}, "Sec-Fetch-Site": {"same-origin"}})
	assert.Equal(t, res.StatusCode, http.StatusSeeOther, "same origin")
}
