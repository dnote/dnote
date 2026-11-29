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
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"github.com/pkg/errors"
)

func getPageBody(t *testing.T, res *http.Response) string {
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(errors.Wrap(err, "reading body"))
	}

	return string(body)
}

func TestHome(t *testing.T) {
	t.Run("with notes", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		a.Clock = clock.NewMock()
		server := MustNewServer(t, &a)
		defer server.Close()

		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
		b := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "golang"}
		testutils.MustExec(t, db.Save(&b), "preparing book")
		n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: b.UUID, Body: "use gofmt"}
		testutils.MustExec(t, db.Save(&n), "preparing note")

		req := testutils.MakeReq(server.URL, "GET", "/", "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, "T-note-count"), false, "stats should be on the stats page")
		assert.Equal(t, strings.Contains(body, "use gofmt"), true, "recent note missing")
		assert.Equal(t, strings.Contains(body, "golang"), true, "book missing")
		assert.Equal(t, strings.Contains(body, `href="/notes/`+n.UUID+`"`), true, "note link missing")
		assert.Equal(t, strings.Contains(body, `href="/?book=`+b.UUID+`"`), true, "book link missing")
		assert.Equal(t, strings.Contains(body, "T-clear-book"), false, "clear filter link without a filter")
		assert.Equal(t, strings.Contains(body, "T-home-empty"), false, "empty state should be hidden")
	})

	t.Run("empty", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		a.Clock = clock.NewMock()
		server := MustNewServer(t, &a)
		defer server.Close()

		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

		req := testutils.MakeReq(server.URL, "GET", "/", "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, "T-home-empty"), true, "empty state missing")
		assert.Equal(t, strings.Contains(body, "dnote config set apiEndpoint "+a.BaseURL+"/api"), true, "api endpoint missing")
		assert.Equal(t, strings.Contains(body, "dnote login -u alice@test.com"), true, "login command missing")
	})

	t.Run("guest", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		server := MustNewServer(t, &a)
		defer server.Close()

		req := testutils.MakeReq(server.URL, "GET", "/", "")
		res := testutils.HTTPDo(t, req)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")
		assert.Equal(t, strings.HasPrefix(res.Header.Get("Location"), "/login"), true, "should redirect to login")
	})
}

func TestHomeBookFilter(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	other := testutils.SetupUserData(db, "bob@test.com", "pass1234")
	golang := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "golang"}
	testutils.MustExec(t, db.Save(&golang), "preparing book")
	js := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "js"}
	testutils.MustExec(t, db.Save(&js), "preparing book")
	otherBook := database.Book{UUID: testutils.MustUUID(t), UserID: other.ID, Label: "secret"}
	testutils.MustExec(t, db.Save(&otherBook), "preparing book")
	for i := 0; i < 8; i++ {
		n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: golang.UUID, Body: fmt.Sprintf("go note %d", i), AddedOn: int64(i)}
		testutils.MustExec(t, db.Save(&n), "preparing note")
	}
	n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: js.UUID, Body: "use prettier", AddedOn: 100}
	testutils.MustExec(t, db.Save(&n), "preparing note")

	t.Run("book", func(t *testing.T) {
		req := testutils.MakeReq(server.URL, "GET", "/?book="+golang.UUID, "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Count(body, `class="note-item"`), 8, "every note in the book should be listed")
		assert.Equal(t, strings.Contains(body, "use prettier"), false, "note from another book listed")
		assert.Equal(t, strings.Contains(body, `book-item book-item-current" href="/?book=`+golang.UUID+`"`), true, "current book not marked")
		assert.Equal(t, strings.Contains(body, `<h2 id="T-book-heading" class="current-book-label">golang</h2>`), true, "book heading missing")
		assert.Equal(t, strings.Contains(body, "T-clear-book"), true, "clear filter link missing")
		noteLinks := regexp.MustCompile(`href="/notes/[0-9a-f-]+\?book=` + golang.UUID + `"`)
		assert.Equal(t, len(noteLinks.FindAllString(body, -1)), 8, "note links should keep the book")
	})

	for _, bookUUID := range []string{otherBook.UUID, testutils.MustUUID(t), "foo"} {
		req := testutils.MakeReq(server.URL, "GET", "/?book="+bookUUID, "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusNotFound, "book "+bookUUID)
	}
}

func TestHomePagination(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	b := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "golang"}
	testutils.MustExec(t, db.Save(&b), "preparing book")
	for i := 0; i < notesPageSize+5; i++ {
		n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: b.UUID, Body: fmt.Sprintf("note %d", i), AddedOn: int64(1000 - i)}
		testutils.MustExec(t, db.Save(&n), "preparing note")
	}

	testCases := []struct {
		path  string
		count int
		label string
		prev  string
		next  string
	}{
		{"/", notesPageSize, "Page 1 of 2", "", `href="/?page=2"`},
		{"/?page=2", 5, "Page 2 of 2", `href="/"`, ""},
		{"/?book=" + b.UUID, notesPageSize, "Page 1 of 2", "", `href="/?book=` + b.UUID + `&amp;page=2"`},
		{"/?book=" + b.UUID + "&page=2", 5, "Page 2 of 2", `href="/?book=` + b.UUID + `"`, ""},
		{"/?q=note&page=2", 5, "Page 2 of 2", `href="/?q=note"`, ""},
		{"/?page=foo", notesPageSize, "Page 1 of 2", "", `href="/?page=2"`},
	}

	for _, tc := range testCases {
		req := testutils.MakeReq(server.URL, "GET", tc.path, "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, tc.path)
		body := getPageBody(t, res)
		assert.Equal(t, strings.Count(body, `class="note-item"`), tc.count, tc.path+" note count mismatch")
		assert.Equal(t, strings.Contains(body, tc.label), true, tc.path+" page label missing")

		if tc.prev == "" {
			assert.Equal(t, strings.Contains(body, `button-disabled"><span aria-hidden="true">←</span> Previous`), true, tc.path+" previous should be disabled")
		} else {
			assert.Equal(t, strings.Contains(body, tc.prev+` rel="prev"`), true, tc.path+" previous link mismatch")
		}
		if tc.next == "" {
			assert.Equal(t, strings.Contains(body, `button-disabled">Next <span aria-hidden="true">→</span>`), true, tc.path+" next should be disabled")
		} else {
			assert.Equal(t, strings.Contains(body, tc.next+` rel="next"`), true, tc.path+" next link mismatch")
		}
	}

	t.Run("one page", func(t *testing.T) {
		req := testutils.MakeReq(server.URL, "GET", "/?q=nomatch", "")
		res := testutils.HTTPAuthDo(t, db, req, user)
		assert.Equal(t, strings.Contains(getPageBody(t, res), "T-pagination"), false, "pagination with one page")
	})
}

func TestHomeSearch(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	other := testutils.SetupUserData(db, "bob@test.com", "pass1234")
	golang := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "golang"}
	testutils.MustExec(t, db.Save(&golang), "preparing book")
	js := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "js"}
	testutils.MustExec(t, db.Save(&js), "preparing book")
	otherBook := database.Book{UUID: testutils.MustUUID(t), UserID: other.ID, Label: "golang"}
	testutils.MustExec(t, db.Save(&otherBook), "preparing book")

	goNote := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: golang.UUID, Body: "format code with gofmt <b>always</b>"}
	testutils.MustExec(t, db.Save(&goNote), "preparing note")
	jsNote := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: js.UUID, Body: "format code with prettier"}
	testutils.MustExec(t, db.Save(&jsNote), "preparing note")
	unrelated := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: js.UUID, Body: "closures capture variables"}
	testutils.MustExec(t, db.Save(&unrelated), "preparing note")
	otherNote := database.Note{UUID: testutils.MustUUID(t), UserID: other.ID, BookUUID: otherBook.UUID, Body: "format secrets"}
	testutils.MustExec(t, db.Save(&otherNote), "preparing note")

	get := func(t *testing.T, path string) string {
		req := testutils.MakeReq(server.URL, "GET", path, "")
		res := testutils.HTTPAuthDo(t, db, req, user)
		assert.StatusCodeEquals(t, res, http.StatusOK, path)
		return getPageBody(t, res)
	}

	t.Run("all books", func(t *testing.T) {
		body := get(t, "/?q=format+code")

		assert.Equal(t, strings.Contains(body, "2 results"), true, "result count missing")
		assert.Equal(t, strings.Contains(body, `id="T-clear-search" class="clear-search" href="/"`), true, "clear search link missing")
		assert.Equal(t, strings.Count(body, `class="note-item"`), 2, "result count mismatch")
		assert.Equal(t, strings.Contains(body, "<mark>format</mark>"), true, "match not marked")
		assert.Equal(t, strings.Contains(body, "&lt;b&gt;always&lt;/b&gt;"), true, "note HTML should be escaped")
		assert.Equal(t, strings.Contains(body, "closures"), false, "unrelated note listed")
		assert.Equal(t, strings.Contains(body, "secrets"), false, "other user's note listed")
		assert.Equal(t, strings.Contains(body, `href="/notes/`+goNote.UUID+`?q=format&#43;code"`), true, "note link should keep the search")
	})

	t.Run("in a book", func(t *testing.T) {
		body := get(t, "/?q=format&book="+js.UUID)

		assert.Equal(t, strings.Contains(body, "1 result</h1>"), true, "result count missing")
		assert.Equal(t, strings.Contains(body, "prettier"), true, "match in book missing")
		assert.Equal(t, strings.Contains(body, "gofmt"), false, "match in another book listed")
		assert.Equal(t, strings.Contains(body, `id="T-clear-book" class="current-book-clear" href="/?q=format"`), true, "clearing the book should keep the search")
	})

	t.Run("no match", func(t *testing.T) {
		body := get(t, `/?q="unmatched`)

		assert.Equal(t, strings.Contains(body, "No notes match."), true, "empty state missing")
		assert.Equal(t, strings.Contains(body, `<button class="button button-secondary" type="submit">Search</button>`), true, "search button missing")
	})

	t.Run("blank", func(t *testing.T) {
		body := get(t, "/?q=+++")

		assert.Equal(t, strings.Contains(body, "Recent notes"), true, "blank search should list recent notes")
		assert.Equal(t, strings.Contains(body, "T-clear-search"), false, "clear search link without a search")
		assert.Equal(t, strings.Count(body, `class="note-item"`), 3, "recent notes count mismatch")
	})
}

func TestHomeMoreBooks(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	for i := 0; i < homeListLimit+2; i++ {
		b := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: fmt.Sprintf("book-%d", i)}
		testutils.MustExec(t, db.Save(&b), "preparing book")
	}

	req := testutils.MakeReq(server.URL, "GET", "/", "")
	res := testutils.HTTPAuthDo(t, db, req, user)

	assert.StatusCodeEquals(t, res, http.StatusOK, "")
	body := getPageBody(t, res)
	assert.Equal(t, strings.Contains(body, "and 2 more"), true, "more books toggle missing")
	assert.Equal(t, strings.Count(body, `class="book-item`), homeListLimit+2, "every book should be in the page")
	assert.Equal(t, strings.Contains(body, `class="book-list-more" hidden>`), true, "more books should start hidden")
	assert.Equal(t, strings.Contains(body, `aria-expanded="false"`), true, "toggle should start collapsed")

	// The more books start shown if the current book is one of them.
	stats, err := a.GetBookStats(user.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	last := stats[len(stats)-1]
	req = testutils.MakeReq(server.URL, "GET", "/?book="+last.UUID, "")
	res = testutils.HTTPAuthDo(t, db, req, user)

	assert.StatusCodeEquals(t, res, http.StatusOK, "")
	body = getPageBody(t, res)
	assert.Equal(t, strings.Contains(body, `class="book-list-more">`), true, "more books should be shown")
	assert.Equal(t, strings.Contains(body, `aria-expanded="true"`), true, "toggle should be expanded")
}

func TestListTitle(t *testing.T) {
	book := &app.BookStat{Label: "golang"}

	testCases := []struct {
		book     *app.BookStat
		search   string
		page     int
		expected string
	}{
		{nil, "", 1, "Home"},
		{nil, "", 2, "Home, page 2"},
		{book, "", 1, "golang"},
		{nil, "foo", 1, "Search: foo"},
		{book, "foo", 3, "Search: foo in golang, page 3"},
	}

	for _, tc := range testCases {
		assert.Equal(t, listTitle(tc.book, tc.search, tc.page), tc.expected, "title mismatch")
	}
}

func TestStatsPage(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	b := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "golang"}
	testutils.MustExec(t, db.Save(&b), "preparing book")
	n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: b.UUID, Body: "use gofmt"}
	testutils.MustExec(t, db.Save(&n), "preparing note")

	req := testutils.MakeReq(server.URL, "GET", "/stats", "")
	res := testutils.HTTPAuthDo(t, db, req, user)

	assert.StatusCodeEquals(t, res, http.StatusOK, "")
	body := getPageBody(t, res)
	assert.Equal(t, strings.Contains(body, `id="T-note-count" class="stat-value">1<`), true, "note count missing")
	assert.Equal(t, strings.Contains(body, `id="T-book-count" class="stat-value">1<`), true, "book count missing")

	t.Run("guest", func(t *testing.T) {
		req := testutils.MakeReq(server.URL, "GET", "/stats", "")
		res := testutils.HTTPDo(t, req)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")
	})
}

func TestSettingsPage(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

	req := testutils.MakeReq(server.URL, "GET", "/settings", "")
	res := testutils.HTTPAuthDo(t, db, req, user)

	assert.StatusCodeEquals(t, res, http.StatusOK, "")
	assert.Equal(t, strings.Contains(getPageBody(t, res), "T-settings-page"), true, "settings page missing")
}

func TestNotePreview(t *testing.T) {
	testCases := []struct {
		body     string
		max      int
		expected string
	}{
		{body: "hello", max: 10, expected: "hello"},
		{body: "# title\n\n  some   text\n", max: 50, expected: "# title some text"},
		{body: "hello world", max: 5, expected: "hello…"},
		{body: "안녕하세요 세계", max: 3, expected: "안녕하…"},
		{body: "", max: 5, expected: ""},
	}

	for idx, tc := range testCases {
		assert.Equal(t, notePreview(tc.body, tc.max), tc.expected, fmt.Sprintf("result mismatch for case %d", idx))
	}
}

func TestFormatCount(t *testing.T) {
	testCases := []struct {
		n        int64
		expected string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{1234567, "1,234,567"},
		{-1234, "-1,234"},
	}

	for _, tc := range testCases {
		assert.Equal(t, formatCount(tc.n), tc.expected, fmt.Sprintf("result mismatch for %d", tc.n))
	}
}
