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
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"gorm.io/gorm"
)

func setupPagesServer(t *testing.T) (*gorm.DB, string, func()) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)

	return db, server.URL, server.Close
}

func setupPagesBook(t *testing.T, db *gorm.DB, userID int, label string) database.Book {
	b := database.Book{UUID: testutils.MustUUID(t), UserID: userID, Label: label}
	testutils.MustExec(t, db.Save(&b), "preparing book")
	return b
}

func setupPagesNote(t *testing.T, db *gorm.DB, userID int, bookUUID, body string) database.Note {
	n := database.Note{UUID: testutils.MustUUID(t), UserID: userID, BookUUID: bookUUID, Body: body}
	testutils.MustExec(t, db.Save(&n), "preparing note")
	return n
}

func TestNotePage(t *testing.T) {
	db, url, done := setupPagesServer(t)
	defer done()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	other := testutils.SetupUserData(db, "bob@test.com", "pass1234")
	b := setupPagesBook(t, db, user.ID, "golang")
	longBody := "first line\n\n" + strings.Repeat("가", 300) + " end of note"
	n := setupPagesNote(t, db, user.ID, b.UUID, longBody)
	deleted := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: b.UUID, Body: "gone", Deleted: true}
	testutils.MustExec(t, db.Save(&deleted), "preparing deleted note")

	t.Run("owner", func(t *testing.T) {
		req := testutils.MakeReq(url, "GET", "/notes/"+n.UUID, "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, "<p>first line</p>"), true, "first paragraph missing")
		assert.Equal(t, strings.Contains(body, strings.Repeat("가", 300)+" end of note"), true, "full note body missing")
		assert.Equal(t, strings.Contains(body, `book-item book-item-current" href="/?book=`+b.UUID+`" aria-current="true"`), true, "current book not marked")
		assert.Equal(t, strings.Contains(body, "<title>first line "), true, "title should start with the note")
		assert.Equal(t, strings.Contains(body, `class="note-item"`), false, "the note list should be replaced by the note")
		assert.Equal(t, strings.Contains(body, "T-note-search"), true, "search should stay on a note")
		assert.Equal(t, strings.Contains(body, "T-book-heading"), false, "book row without a book filter")
		assert.Equal(t, strings.Contains(body, `id="T-note-back" class="note-back" href="/"`), true, "back link missing")
	})

	t.Run("from a book", func(t *testing.T) {
		req := testutils.MakeReq(url, "GET", "/notes/"+n.UUID+"?book="+b.UUID+"&page=2", "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, `id="T-note-back" class="note-back" href="/?book=`+b.UUID+`&amp;page=2"`), true, "back link to book missing")
		assert.Equal(t, strings.Contains(body, `<h2 id="T-book-heading" class="current-book-label">golang</h2>`), true, "book row should stay on a note")
	})

	testCases := []struct {
		name string
		path string
		user database.User
	}{
		{"other user", "/notes/" + n.UUID, other},
		{"deleted", "/notes/" + deleted.UUID, user},
		{"nonexistent", "/notes/" + testutils.MustUUID(t), user},
		{"invalid uuid", "/notes/foo", user},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := testutils.MakeReq(url, "GET", tc.path, "")
			res := testutils.HTTPAuthDo(t, db, req, tc.user)

			assert.StatusCodeEquals(t, res, http.StatusNotFound, "")
		})
	}

	t.Run("guest", func(t *testing.T) {
		req := testutils.MakeReq(url, "GET", "/notes/"+n.UUID, "")
		res := testutils.HTTPDo(t, req)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")
		assert.Equal(t, strings.HasPrefix(res.Header.Get("Location"), "/login"), true, "should redirect to login")
	})
}

func TestRenderMarkdown(t *testing.T) {
	testCases := []struct {
		body     string
		expected string
	}{
		{body: "**bold**", expected: "<p><strong>bold</strong></p>\n"},
		{body: "line one\nline two", expected: "<p>line one<br>\nline two</p>\n"},
		{body: "- [x] done", expected: `<ul>` + "\n" + `<li><input checked="" disabled="" type="checkbox"> done</li>` + "\n</ul>\n"},
		{body: "<script>alert(1)</script>", expected: "<!-- raw HTML omitted -->\n"},
		{body: "[x](javascript:alert(1))", expected: `<p><a href="">x</a></p>` + "\n"},
		{body: "# One\n###### Six", expected: "<h2>One</h2>\n<h6>Six</h6>\n"},
		{body: "| a |\n| - |\n| b |", expected: `<div class="table-scroll"><table>` + "\n<thead>\n<tr>\n<th>a</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>b</td>\n</tr>\n</tbody>\n</table></div>\n"},
	}

	for idx, tc := range testCases {
		got, err := renderMarkdown(tc.body)
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, string(got), tc.expected, fmt.Sprintf("result mismatch for case %d", idx))
	}
}
