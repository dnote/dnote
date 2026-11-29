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
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/migrate"
	"github.com/dnote/dnote/pkg/clock"
)

func setupBrowserTest(t *testing.T) context.DnoteCtx {
	db := database.InitTestMemoryDB(t)
	t.Cleanup(func() { db.Close() })

	bookUUID := "test-book-uuid"
	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bookUUID, "golang")
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)",
		"note-1", bookUUID, "# Title\n**bold** <script>alert(1)</script>", 1515199943000000000)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)",
		"note-2", bookUUID, "日本語 `code`", 1515199944000000000)

	database.MustExec(t, "inserting empty book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "empty-book-uuid", "empty")
	database.MustExec(t, "inserting deleted book", db, "INSERT INTO books (uuid, label, deleted) VALUES (?, ?, ?)", "deleted-book-uuid", "trash", true)

	return context.DnoteCtx{DB: db}
}

// get requests a path from a test server for ctx.
func get(t *testing.T, ctx context.DnoteCtx, path string) (int, string) {
	srv := httptest.NewServer(newHandler(ctx, newPages(loadTimeout)))
	defer srv.Close()

	res, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}

	return res.StatusCode, string(b)
}

// page returns the body of a page that should load.
func page(t *testing.T, ctx context.DnoteCtx, path string) string {
	code, body := get(t, ctx, path)
	assert.Equal(t, code, http.StatusOK, "status mismatch")

	return body
}

func TestNotePage(t *testing.T) {
	ctx := setupBrowserTest(t)

	body := page(t, ctx, "/note-1")
	assert.Equal(t, strings.Contains(body, "<title>Note 1 in golang</title>"), true, "title mismatch")
	assert.Equal(t, strings.Count(body, "<h1"), 1, "should only have the note's own top-level heading")
	assert.Equal(t, strings.Contains(body, "<h1>Title</h1>"), true, "should render headings")
	assert.Equal(t, strings.Contains(body, "<strong>bold</strong>"), true, "should render markdown")
	assert.Equal(t, strings.Contains(body, "<script>alert(1)</script>"), false, "should leave out raw HTML")
	assert.Equal(t, strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;"), true, "should show the escaped raw markdown")
	assert.Equal(t, strings.Contains(body, "日本語"), false, "should only include the note")
	assert.Equal(t, strings.Contains(body, `<dd class="mono">note-1</dd>`), true, "should show the uuid")
	assert.Equal(t, strings.Contains(body, `<a href="/books/test-book-uuid">golang</a>`), true, "should link to the book")
	assert.Equal(t, strings.Contains(body, "1515199943000000000"), true, "should show the raw added time")
	assert.Equal(t, strings.Contains(body, `<span class="muted">never</span>`), true, "should show the note was never edited")
	assert.Equal(t, strings.Contains(body, `<form action="/search">`), true, "should show the search box")
	assert.Equal(t, strings.Contains(body, `<nav class="title" aria-label="Breadcrumb"><a href="/books/test-book-uuid">golang</a> <span class="muted">/ 1</span></nav>`), true, "should show the breadcrumb")
	assert.Equal(t, strings.Index(body, "Raw markdown") < strings.Index(body, "Raw JSON"), true, "should show the raw JSON below the raw markdown")
	assert.Equal(t, strings.Contains(body, `&#34;uuid&#34;: &#34;note-1&#34;`), true, "should show the note as JSON")
	assert.Equal(t, strings.Contains(body, `&#34;edited_on&#34;: null`), true, "should show the JSON edited time")
	assert.Equal(t, strings.Contains(body, `new EventSource("/events?page=" + page)`), true, "should connect to the server")
}

func TestNotePageSize(t *testing.T) {
	ctx := setupBrowserTest(t)

	body := page(t, ctx, "/note-2")
	assert.Equal(t, strings.Contains(body, "10 characters · 16 bytes · 1 lines · 2 words"), true, "size mismatch")
}

func TestNotePageReload(t *testing.T) {
	ctx := setupBrowserTest(t)
	database.MustExec(t, "editing note", ctx.DB, "UPDATE notes SET body = ? WHERE uuid = ?", "edited", "note-1")

	body := page(t, ctx, "/note-1")
	assert.Equal(t, strings.Contains(body, "edited"), true, "should serve the edited note")
}

func TestNoteLinks(t *testing.T) {
	ctx := setupBrowserTest(t)
	database.MustExec(t, "inserting note 3", ctx.DB, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)",
		"note-3", "test-book-uuid", "## See also\nthe [first note](note-1)", 1515199945000000000)

	body := page(t, ctx, "/note-3")
	assert.Equal(t, strings.Contains(body, `<a href="note-1">first note</a>`), true, "should link to the note uuid")
}

func TestBooksPage(t *testing.T) {
	ctx := setupBrowserTest(t)

	body := page(t, ctx, "/")
	assert.Equal(t, strings.Contains(body, `<a href="/books/test-book-uuid">golang</a> <span class="muted">2</span>`), true, "should list the book with its note count")
	assert.Equal(t, strings.Contains(body, `<a href="/books/empty-book-uuid">empty</a> <span class="muted">0</span>`), true, "should list the empty book")
	assert.Equal(t, strings.Contains(body, "trash"), false, "should leave out deleted books")
	assert.Equal(t, strings.Contains(body, `<a href="/about">About</a>`), true, "should link to the about page")

	for _, path := range []string{"/books/test-book-uuid", "/search?q=bold", "/note-1"} {
		assert.Equal(t, strings.Contains(page(t, ctx, path), `href="/about"`), false, path+" should not link to the about page")
	}
}

func TestBooksPageEmpty(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	t.Cleanup(func() { db.Close() })

	body := page(t, context.DnoteCtx{DB: db}, "/")
	assert.Equal(t, strings.Contains(body, "No books"), true, "should say there are no books")
}

func TestBookPage(t *testing.T) {
	ctx := setupBrowserTest(t)

	body := page(t, ctx, "/books/test-book-uuid")
	assert.Equal(t, strings.Contains(body, "<title>golang</title>"), true, "title mismatch")
	assert.Equal(t, strings.Contains(body, `<a href="/note-1"><span class="mono muted">1</span> # Title</a>`), true, "should list the first line of note 1")
	assert.Equal(t, strings.Contains(body, `<a href="/note-2"><span class="mono muted">2</span> 日本語 `+"`code`"+`</a>`), true, "should list note 2")
	assert.Equal(t, strings.Index(body, "/note-1") < strings.Index(body, "/note-2"), true, "should list the oldest note first")

	database.MustExec(t, "inserting empty note", ctx.DB, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-3", "test-book-uuid", "", 1515199945000000000)
	body = page(t, ctx, "/books/test-book-uuid")
	assert.Equal(t, strings.Contains(body, `<span class="mono muted">3</span> (empty)</a>`), true, "should name links to empty notes")

	body = page(t, ctx, "/books/empty-book-uuid")
	assert.Equal(t, strings.Contains(body, "No notes"), true, "should say the book has no notes")
}

func TestSearchPage(t *testing.T) {
	ctx := setupBrowserTest(t)

	body := page(t, ctx, "/search?q=bold")
	assert.Equal(t, strings.Contains(body, "1 results for “bold”"), true, "should show the result count")
	assert.Equal(t, strings.Contains(body, `<a href="/note-1">`), true, "should link to the matching note")
	assert.Equal(t, strings.Contains(body, "<mark>bold</mark>"), true, "should highlight the match")
	assert.Equal(t, strings.Contains(body, "</mark>** &lt;script&gt;alert(1)&lt;/script&gt;</div></a>"), true, "should include the snippet in the link")
	assert.Equal(t, strings.Contains(body, "<script>alert(1)</script>"), false, "should escape the snippet")
	assert.Equal(t, strings.Contains(body, `name="q" value="bold"`), true, "should keep the query in the search box")

	body = page(t, ctx, "/search?q=%E6%97%A5%E6%9C%AC%E8%AA%9E")
	assert.Equal(t, strings.Contains(body, `<a href="/note-2">`), true, "should match multibyte text")

	body = page(t, ctx, "/search?q=nomatch")
	assert.Equal(t, strings.Contains(body, "0 results"), true, "should show no results")

	for _, path := range []string{"/search", "/search?q=+"} {
		body = page(t, ctx, path)
		assert.Equal(t, strings.Contains(body, "<h1>Search</h1>"), true, "should show an empty search page")
	}
}

func TestHighlight(t *testing.T) {
	got := highlight("a <b> & <dnotehl>match</dnotehl>")
	assert.Equal(t, string(got), "a &lt;b&gt; &amp; <mark>match</mark>", "highlight mismatch")
}

func TestPageNotFound(t *testing.T) {
	ctx := setupBrowserTest(t)

	for _, path := range []string{"/x", "/note-2/x", "/books/x", "/books/deleted-book-uuid", "/books"} {
		t.Run(path, func(t *testing.T) {
			code, _ := get(t, ctx, path)
			assert.Equal(t, code, http.StatusNotFound, "status mismatch")
		})
	}
}

func TestServePageError(t *testing.T) {
	srv := httptest.NewServer(servePage(context.DnoteCtx{}, func(context.DnoteCtx, io.Writer, *http.Request) error {
		return errors.New("boom")
	}))
	defer srv.Close()

	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	assert.Equal(t, res.StatusCode, http.StatusInternalServerError, "status mismatch")
}

func TestBrowseNotFound(t *testing.T) {
	ctx := setupBrowserTest(t)

	orig := openBrowser
	openBrowser = func(url string) error {
		t.Fatal("should not open a browser")
		return nil
	}
	t.Cleanup(func() { openBrowser = orig })

	var out bytes.Buffer
	assert.NotEqual(t, browse(ctx, &out, "99"), nil, "should fail for a missing note")
	assert.NotEqual(t, browseBook(ctx, &out, "nope"), nil, "should fail for a missing book")
	assert.NotEqual(t, browseBook(ctx, &out, "trash"), nil, "should fail for a deleted book")
	assert.Equal(t, out.String(), "", "should not print anything")
}

func TestAboutPage(t *testing.T) {
	ctx := setupBrowserTest(t)
	mock := clock.NewMock()
	mock.SetNow(time.Unix(1000, 0))
	ctx.Clock = mock
	ctx.Version = "1.2.3"
	ctx.APIEndpoint = "https://api.example.com"
	ctx.Editor = "vim"
	ctx.SessionKey = "secret-session-key"
	ctx.SessionKeyExpiry = 2000

	database.MustExec(t, "setting schema", ctx.DB, "INSERT INTO system (key, value) VALUES (?, ?)", "schema", "15")
	database.MustExec(t, "setting last sync", ctx.DB, "INSERT INTO system (key, value) VALUES (?, ?)", "last_sync_time", "1500")
	database.MustExec(t, "setting last max usn", ctx.DB, "INSERT INTO system (key, value) VALUES (?, ?)", "last_max_usn", "63")
	database.MustExec(t, "marking note dirty", ctx.DB, "UPDATE notes SET dirty = true WHERE uuid = ?", "note-1")
	database.MustExec(t, "inserting deleted note", ctx.DB, "INSERT INTO notes (uuid, book_uuid, body, added_on, deleted, dirty) VALUES (?, ?, ?, ?, ?, ?)", "note-9", "test-book-uuid", "", 1, true, true)

	body := page(t, ctx, "/about")
	assert.Equal(t, strings.Contains(body, "<dt>version</dt><dd class=\"mono\">1.2.3</dd>"), true, "should show the version")
	assert.Equal(t, strings.Contains(body, fmt.Sprintf(`<dd class="mono">15 <span class="muted">of %d</span></dd>`, len(migrate.LocalSequence))), true, "should show the schema")
	assert.Equal(t, strings.Contains(body, "https://api.example.com"), true, "should show the api endpoint")
	assert.Equal(t, strings.Contains(body, "<dt>signed in</dt><dd>yes"), true, "should show the user is signed in")
	assert.Equal(t, strings.Contains(body, "secret-session-key"), false, "should not show the session key")
	assert.Equal(t, strings.Contains(body, `<dt>last max usn</dt><dd class="mono">63</dd>`), true, "should show the last max usn")
	assert.Equal(t, strings.Contains(body, "<dt>unsynced changes</dt><dd>0 books · 1 notes</dd>"), true, "should count unsynced changes")
	assert.Equal(t, strings.Contains(body, "<dt>unsynced deletes</dt><dd>0 books · 1 notes</dd>"), true, "should count unsynced deletes")
	assert.Equal(t, strings.Contains(body, "<dt>books</dt><dd>2</dd>"), true, "should count books")
	assert.Equal(t, strings.Contains(body, "<dt>notes</dt><dd>2</dd>"), true, "should count notes")
	assert.Equal(t, strings.Contains(body, "<dt>last upgrade check</dt><dd>never</dd>"), true, "should show a missing time as never")
	assert.Equal(t, strings.Contains(body, `<a href="/about">About</a>`), false, "should not link to the about page")
}

func TestAboutPageSignedOut(t *testing.T) {
	ctx := setupBrowserTest(t)
	mock := clock.NewMock()
	mock.SetNow(time.Unix(3000, 0))
	ctx.Clock = mock
	ctx.SessionKey = "expired"
	ctx.SessionKeyExpiry = 2000

	body := page(t, ctx, "/about")
	assert.Equal(t, strings.Contains(body, "<dt>signed in</dt><dd>no</dd>"), true, "should treat an expired session as signed out")
	assert.Equal(t, strings.Contains(body, "<dt>last sync</dt><dd>never</dd>"), true, "should show a missing sync as never")
}

func TestCheckHost(t *testing.T) {
	ctx := setupBrowserTest(t)
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = checkHost(srv.Listener.Addr().String(), newHandler(ctx, newPages(loadTimeout)))
	srv.Start()
	defer srv.Close()

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	testCases := []struct {
		host string
		code int
	}{
		{"", http.StatusOK},
		{"evil.example.com", http.StatusForbidden},
		{"localhost:" + port, http.StatusForbidden},
	}

	for _, tc := range testCases {
		t.Run(tc.host, func(t *testing.T) {
			req, err := http.NewRequest("GET", srv.URL+"/", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.host != "" {
				req.Host = tc.host
			}

			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()

			assert.Equal(t, res.StatusCode, tc.code, "status mismatch")
		})
	}
}

// isDone reports whether done closes within d.
func isDone(p *pages, d time.Duration) bool {
	select {
	case <-p.done:
		return true
	case <-time.After(d):
		return false
	}
}

func TestPagesClose(t *testing.T) {
	p := newPages(loadTimeout)
	p.load()
	p.connect("a")
	p.close("a")
	assert.Equal(t, isDone(p, time.Second), true, "should stop when the last page closes")
}

func TestPagesNavigate(t *testing.T) {
	p := newPages(loadTimeout)
	p.load()
	p.connect("a")

	// The browser requests the next page before the current one closes.
	p.load()
	p.close("a")
	assert.Equal(t, isDone(p, 50*time.Millisecond), false, "should wait for the next page")

	p.connect("b")
	assert.Equal(t, isDone(p, 50*time.Millisecond), false, "should not stop while the next page is open")

	p.close("b")
	assert.Equal(t, isDone(p, time.Second), true, "should stop when the next page closes")
}

func TestPagesOpen(t *testing.T) {
	p := newPages(loadTimeout)
	assert.Equal(t, isDone(p, 50*time.Millisecond), false, "should not stop before a page opens")

	p.load()
	p.connect("a")
	p.load()
	p.connect("b")
	p.close("a")
	assert.Equal(t, isDone(p, 50*time.Millisecond), false, "should not stop while a page is open")

	// A page that disconnects without closing may come back.
	p.connect("b")
	assert.Equal(t, isDone(p, 50*time.Millisecond), false, "should not stop for a disconnected page")
}

func TestPagesLoadTimeout(t *testing.T) {
	p := newPages(20 * time.Millisecond)
	p.load()
	p.connect("a")
	p.load()
	p.close("a")
	assert.Equal(t, isDone(p, time.Second), true, "should stop if the next page never connects")
}

func TestPageEvents(t *testing.T) {
	p := newPages(loadTimeout)
	srv := httptest.NewServer(newHandler(setupBrowserTest(t), p))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	assert.Equal(t, res.Header.Get("Cache-Control"), "no-store", "should keep pages out of the cache")

	req, err := http.NewRequest("GET", srv.URL+"/favicon.ico", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Sec-Fetch-Dest", "image")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	res, err = http.Get(srv.URL + "/events?page=a")
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, res.Header.Get("Content-Type"), "text/event-stream", "content type mismatch")
	res.Body.Close()
	assert.Equal(t, isDone(p, 50*time.Millisecond), false, "should not stop when a page disconnects")

	res, err = http.Post(srv.URL+"/closed?page=a", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	assert.Equal(t, isDone(p, time.Second), true, "should stop when the page closes")
}
