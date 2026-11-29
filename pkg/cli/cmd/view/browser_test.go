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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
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

	return context.DnoteCtx{DB: db}
}

func render(t *testing.T, ctx context.DnoteCtx, uuid string) string {
	var buf bytes.Buffer
	if err := noteRenderer(ctx)(&buf, uuid); err != nil {
		t.Fatal(err)
	}

	return buf.String()
}

func TestNoteRenderer(t *testing.T) {
	ctx := setupBrowserTest(t)

	page := render(t, ctx, "note-1")
	assert.Equal(t, strings.Contains(page, "<title>Note 1 in golang</title>"), true, "title mismatch")
	assert.Equal(t, strings.Contains(page, "<h1>Title</h1>"), true, "should render headings")
	assert.Equal(t, strings.Contains(page, "<strong>bold</strong>"), true, "should render markdown")
	assert.Equal(t, strings.Contains(page, "<script>alert(1)</script>"), false, "should leave out raw HTML")
	assert.Equal(t, strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;"), true, "should show the escaped raw markdown")
	assert.Equal(t, strings.Contains(page, "日本語"), false, "should only include the note")
	assert.Equal(t, strings.Contains(page, `<dd class="mono">note-1</dd>`), true, "should show the uuid")
	assert.Equal(t, strings.Contains(page, `<dd class="mono">test-book-uuid</dd>`), true, "should show the book uuid")
	assert.Equal(t, strings.Contains(page, "1515199943000000000"), true, "should show the raw added time")
	assert.Equal(t, strings.Contains(page, `<span class="muted">never</span>`), true, "should show the note was never edited")
}

func TestNoteRendererSize(t *testing.T) {
	ctx := setupBrowserTest(t)

	page := render(t, ctx, "note-2")
	assert.Equal(t, strings.Contains(page, "10 characters · 16 bytes · 1 lines · 2 words"), true, "size mismatch")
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
	assert.Equal(t, out.String(), "", "should not print anything")
}

func TestPageHandler(t *testing.T) {
	ctx := setupBrowserTest(t)
	srv := httptest.NewServer(newHandler(noteRenderer(ctx)))
	defer srv.Close()

	get := func(path string) (int, string) {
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

	t.Run("note", func(t *testing.T) {
		code, body := get("/note-1")
		assert.Equal(t, code, http.StatusOK, "status mismatch")
		assert.Equal(t, strings.Contains(body, "<strong>bold</strong>"), true, "should serve the note")
	})

	t.Run("edits show on reload", func(t *testing.T) {
		database.MustExec(t, "editing note", ctx.DB, "UPDATE notes SET body = ? WHERE uuid = ?", "edited", "note-1")

		_, body := get("/note-1")
		assert.Equal(t, strings.Contains(body, "edited"), true, "should serve the edited note")
	})

	t.Run("note uuid", func(t *testing.T) {
		code, body := get("/note-2")
		assert.Equal(t, code, http.StatusOK, "status mismatch")
		assert.Equal(t, strings.Contains(body, "日本語"), true, "should serve the note with the uuid")
	})

	for _, path := range []string{"/", "/x", "/note-2/x"} {
		t.Run(path, func(t *testing.T) {
			code, _ := get(path)
			assert.Equal(t, code, http.StatusNotFound, "status mismatch")
		})
	}
}

func TestPageHandlerRenderError(t *testing.T) {
	srv := httptest.NewServer(newHandler(func(io.Writer, string) error { return errors.New("boom") }))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/note-1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	assert.Equal(t, res.StatusCode, http.StatusInternalServerError, "status mismatch")
}

func TestNoteLinks(t *testing.T) {
	ctx := setupBrowserTest(t)
	database.MustExec(t, "inserting note 3", ctx.DB, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)",
		"note-3", "test-book-uuid", "## See also\nthe [first note](note-1)", 1515199945000000000)

	t.Run("link", func(t *testing.T) {
		page := render(t, ctx, "note-3")
		assert.Equal(t, strings.Contains(page, `<a href="note-1">first note</a>`), true, "should link to the note uuid")
	})
}
