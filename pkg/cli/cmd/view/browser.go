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
	stdcontext "context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/cli/markdown"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/cli/search"
)

// openBrowser opens a URL in the default web browser.
var openBrowser = func(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}

	return cmd.Start()
}

type pageData struct {
	RowID    int
	UUID     string
	Book     string
	BookUUID string
	AddedOn  int64
	EditedOn int64
	USN      int
	Dirty    bool
	Raw      string
	// Fields is the note's fields as a JSON object.
	Fields string
	Body   template.HTML
	JSON   string
	// Chips are the fields to show.
	Chips []fieldChip
	// Token lets the page's forms change the note's fields.
	Token string
}

// Added returns when the note was added.
func (d pageData) Added() time.Time { return time.Unix(0, d.AddedOn) }

// Edited returns when the note was last edited.
func (d pageData) Edited() time.Time { return time.Unix(0, d.EditedOn) }

// Runes returns the number of characters in the note.
func (d pageData) Runes() int { return utf8.RuneCountInString(d.Raw) }

// Bytes returns the size of the note in bytes.
func (d pageData) Bytes() int { return len(d.Raw) }

// Lines returns the number of lines in the note.
func (d pageData) Lines() int { return strings.Count(strings.TrimRight(d.Raw, "\n"), "\n") + 1 }

// Words returns the number of words in the note.
func (d pageData) Words() int { return len(strings.Fields(d.Raw)) }

// layoutData is the data for every page.
type layoutData struct {
	Title string
	Query string
	Page  any
	// Home shows the footer with the about link.
	Home bool
}

const layoutTmpl = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
:root {
  color-scheme: light dark;
  --bg: #ffffff; --text: #18181b; --muted: #6b6b76; --border: #e6e6ea; --code: #f4f4f6;
}
@media (prefers-color-scheme: dark) {
  :root { --bg: #0e0e11; --text: #ececf0; --muted: #9b9ba6; --border: #2a2a31; --code: #1c1c21; }
}
* { box-sizing: border-box; margin: 0; }
body {
  max-width: 880px; margin: 0 auto; padding: 24px 20px 48px;
  background: var(--bg); color: var(--text);
  font: 16px/1.65 ui-sans-serif, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  overflow-wrap: anywhere;
}
a { color: inherit; }
header { display: flex; align-items: center; gap: 16px; margin-bottom: 32px; }
header a { font-weight: 600; text-decoration: none; }
header a:hover { text-decoration: underline; }
footer { margin-top: 48px; font-size: 13px; color: var(--muted); }
header form { flex: 1; }
header input { width: 100%; padding: 6px 10px; border: 1px solid var(--muted); border-radius: 6px; background: var(--bg); color: var(--text); font: inherit; font-size: 14px; }
h1, .title { font-size: 20px; font-weight: 600; line-height: 1.3; margin-bottom: 16px; }
h2 { font-size: 15px; font-weight: 600; margin-bottom: 8px; }
h2 ~ .fields { margin-bottom: 24px; }
.list { list-style: none; padding: 0; }
.list li { padding: 8px 0; border-top: 1px solid var(--border); }
.list a { text-decoration: none; }
.list a:hover, .list a:hover .snippet { text-decoration: underline; }
.list .snippet { font-size: 14px; color: var(--muted); }
mark { background: none; color: var(--text); font-weight: 600; }
.fields { display: grid; grid-template-columns: max-content 1fr; gap: 4px 20px; margin: 0 0 32px; padding: 14px 16px; border: 1px solid var(--border); border-radius: 8px; font-size: 13px; }
.fields dt { color: var(--muted); }
.chips { display: flex; flex-wrap: wrap; gap: 6px; margin: 0 0 24px; }
.list .chips { margin: 4px 0 0; }
.chip { display: inline-flex; align-items: center; gap: 4px; padding: 1px 4px 1px 9px; border: 1px solid var(--border); border-radius: 999px; font-size: 13px; }
.chip-key { color: var(--muted); }
.chip-key::after { content: ":"; }
a.chip-value { text-decoration: none; padding: 0 4px; border-radius: 4px; }
a.chip-value:hover { background: var(--code); text-decoration: underline; }
.chip-remove { display: inline; }
.chip-remove button { border: 0; background: none; color: var(--muted); font: inherit; cursor: pointer; padding: 0 4px; border-radius: 999px; }
.chip-remove button:hover { color: var(--text); background: var(--code); }
.field-form { display: flex; gap: 6px; margin: 0 0 32px; font-size: 13px; }
.field-form input { flex: 1; max-width: 280px; padding: 4px 8px; border: 1px solid var(--border); border-radius: 6px; background: var(--bg); color: var(--text); font: inherit; }
.field-form button { padding: 4px 10px; border: 1px solid var(--border); border-radius: 6px; background: var(--code); color: var(--text); font: inherit; cursor: pointer; }
.mono, .raw pre { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.muted { color: var(--muted); }
.raw { margin-top: 40px; padding-top: 20px; border-top: 1px solid var(--border); }
.raw + .raw { margin-top: 12px; padding-top: 0; border-top: 0; }
.raw summary { color: var(--muted); font-size: 13px; cursor: pointer; }
.raw pre { margin-top: 12px; padding: 14px 16px; border: 1px solid var(--border); border-radius: 8px; background: var(--code); font-size: 13px; line-height: 1.5; white-space: pre-wrap; }
.markdown > * + * { margin-top: 12px; }
.markdown h1, .markdown h2, .markdown h3, .markdown h4, .markdown h5, .markdown h6 { font-weight: 600; line-height: 1.3; margin-bottom: 0; }
.markdown h1 { font-size: 24px; }
.markdown h2 { font-size: 21px; }
.markdown h3 { font-size: 18px; }
.markdown h4, .markdown h5, .markdown h6 { font-size: 16px; }
.markdown ul, .markdown ol { padding-left: 24px; }
.markdown li + li { margin-top: 4px; }
.markdown li > input[type="checkbox"] { margin-right: 6px; }
.markdown code { padding: 1px 5px; border-radius: 4px; background: var(--code); font: 13px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.markdown pre { padding: 14px 16px; border: 1px solid var(--border); border-radius: 8px; background: var(--code); overflow-x: auto; line-height: 1.5; }
.markdown pre code { padding: 0; background: none; }
.markdown blockquote { padding-left: 14px; border-left: 3px solid var(--border); color: var(--muted); }
.markdown hr { border: 0; border-top: 1px solid var(--border); }
.markdown .table-scroll { overflow-x: auto; }
.markdown table { border-collapse: collapse; overflow-wrap: normal; }
.markdown th, .markdown td { padding: 6px 12px; border: 1px solid var(--border); }
.markdown th { font-weight: 600; background: var(--code); }
.markdown img { max-width: 100%; }
</style>
</head>
<body>
<header>
<a href="/">dnote</a>
<form action="/search"><input type="search" name="q" value="{{.Query}}" placeholder="Search notes" aria-label="Search notes"></form>
</header>
<main>
{{template "page" .Page}}
</main>
{{if .Home}}<footer><a href="/fields">Fields</a> · <a href="/about">About</a></footer>{{end}}
</body>
</html>
`

// newPageTmpl returns a page template that renders inside the layout.
func newPageTmpl(page string) *template.Template {
	t := template.Must(template.New("layout").Funcs(template.FuncMap{"unixTime": unixTime}).Parse(layoutTmpl))
	template.Must(t.New("page").Parse(page))

	return t
}

var booksTmpl = newPageTmpl(`<h1>Books</h1>
{{if .}}<ul class="list">
{{range .}}<li><a href="/books/{{.UUID}}">{{.BookLabel}}</a> <span class="muted">{{.NoteCount}}</span></li>
{{end}}</ul>{{else}}<p class="muted">No books</p>{{end}}`)

var bookTmpl = newPageTmpl(chipsTmpl + `<h1>{{.Label}}</h1>
{{if .Notes}}<ul class="list">
{{range .Notes}}<li><a href="/{{.UUID}}"><span class="mono muted">{{.RowID}}</span> {{or .Excerpt "(empty)"}}</a>{{if .Chips}}
<div class="chips">{{template "chips" .}}</div>{{end}}</li>
{{end}}</ul>{{else}}<p class="muted">No notes</p>{{end}}`)

var searchTmpl = newPageTmpl(`{{if .Query}}<h1>{{len .Results}} results for “{{.Query}}”</h1>
{{if .Results}}<ul class="list">
{{range .Results}}<li><a href="/{{.UUID}}"><span class="muted">{{.Book}}</span> <span class="mono muted">{{.RowID}}</span>
<div class="snippet">{{.Snippet}}</div></a></li>
{{end}}</ul>{{end}}{{else}}<h1>Search</h1>{{end}}`)

var noteTmpl = newPageTmpl(chipsTmpl + `<nav class="title" aria-label="Breadcrumb"><a href="/books/{{.BookUUID}}">{{.Book}}</a> <span class="muted">/ {{.RowID}}</span></nav>
{{if .Chips}}<div class="chips" aria-label="Fields">{{template "chips" .}}</div>{{end}}
<form class="field-form" method="post" action="/{{.UUID}}/fields">
<input type="hidden" name="token" value="{{.Token}}">
<input name="field" placeholder="key=value" aria-label="Field, as key=value" required>
<button name="op" value="set">Set</button>
<button name="op" value="add">Add to list</button>
</form>
<dl class="fields">
<dt>rowid</dt><dd class="mono">{{.RowID}}</dd>
<dt>uuid</dt><dd class="mono">{{.UUID}}</dd>
<dt>book</dt><dd><a href="/books/{{.BookUUID}}">{{.Book}}</a></dd>
<dt>book uuid</dt><dd class="mono">{{.BookUUID}}</dd>
<dt>added</dt><dd>{{.Added.Format "Jan 2, 2006 3:04:05pm MST"}} <span class="mono muted">{{.AddedOn}}</span></dd>
<dt>edited</dt><dd>{{if .EditedOn}}{{.Edited.Format "Jan 2, 2006 3:04:05pm MST"}} <span class="mono muted">{{.EditedOn}}</span>{{else}}<span class="muted">never</span>{{end}}</dd>
<dt>usn</dt><dd class="mono">{{.USN}}</dd>
<dt>dirty</dt><dd class="mono">{{.Dirty}}</dd>
<dt>size</dt><dd>{{.Runes}} characters · {{.Bytes}} bytes · {{.Lines}} lines · {{.Words}} words</dd>
</dl>
<div class="markdown">{{.Body}}</div>
<details class="raw">
<summary>Raw markdown</summary>
<pre>{{.Raw}}</pre>
</details>
<details class="raw">
<summary>Raw JSON</summary>
<pre>{{.JSON}}</pre>
</details>`)

// getPageNote returns the note matching where, with its sync fields.
func getPageNote(ctx context.DnoteCtx, where string, arg any) (pageData, error) {
	var d pageData

	err := ctx.DB.QueryRow(`SELECT notes.rowid, notes.uuid, books.label, books.uuid, notes.added_on, notes.edited_on, notes.usn, notes.dirty, notes.body, notes.fields
		FROM notes
		INNER JOIN books ON books.uuid = notes.book_uuid
		WHERE `+where+` AND notes.deleted = false`, arg).
		Scan(&d.RowID, &d.UUID, &d.Book, &d.BookUUID, &d.AddedOn, &d.EditedOn, &d.USN, &d.Dirty, &d.Raw, &d.Fields)
	if err == sql.ErrNoRows {
		return d, database.NotFoundf("note %v not found", arg)
	} else if err != nil {
		return d, fmt.Errorf("querying the note: %w", err)
	}

	return d, nil
}

// getBookUUID returns the uuid of the book with a label.
func getBookUUID(ctx context.DnoteCtx, label string) (string, error) {
	var uuid string
	err := ctx.DB.QueryRow("SELECT uuid FROM books WHERE label = ? AND deleted = false", label).Scan(&uuid)
	if err == sql.ErrNoRows {
		return "", database.NotFoundf("book %s not found", label)
	} else if err != nil {
		return "", fmt.Errorf("querying the book: %w", err)
	}

	return uuid, nil
}

// getBookLabel returns the label of the book with a uuid.
func getBookLabel(ctx context.DnoteCtx, uuid string) (string, error) {
	var label string
	err := ctx.DB.QueryRow("SELECT label FROM books WHERE uuid = ? AND deleted = false", uuid).Scan(&label)
	if err == sql.ErrNoRows {
		return "", database.NotFoundf("book %s not found", uuid)
	} else if err != nil {
		return "", fmt.Errorf("querying the book: %w", err)
	}

	return label, nil
}

// noteItem is a note in a list of notes.
type noteItem struct {
	RowID   int
	UUID    string
	Excerpt string
	Chips   []fieldChip
	// Token is empty: lists don't edit fields.
	Token string
}

// searchItem is a note in the search results.
type searchItem struct {
	RowID   int
	UUID    string
	Book    string
	Snippet template.HTML
}

// highlight escapes a search snippet and marks its matches.
func highlight(snippet string) template.HTML {
	s := template.HTMLEscapeString(snippet)
	s = strings.ReplaceAll(s, "&lt;dnotehl&gt;", "<mark>")
	s = strings.ReplaceAll(s, "&lt;/dnotehl&gt;", "</mark>")

	return template.HTML(s)
}

// renderBooks writes the page listing all books.
func renderBooks(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
	books, err := queryBooks(ctx)
	if err != nil {
		return err
	}

	return booksTmpl.Execute(w, layoutData{Title: "Books", Page: books, Home: true})
}

// renderBook writes the page listing the notes in a book.
func renderBook(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
	label, err := getBookLabel(ctx, r.PathValue("uuid"))
	if err != nil {
		return err
	}

	infos, err := queryNotes(ctx, label, listflags.Options{})
	if err != nil {
		return err
	}

	notes := []noteItem{}
	for _, info := range infos {
		excerpt, _ := formatBody(info.Content)
		notes = append(notes, noteItem{RowID: info.RowID, UUID: info.UUID, Excerpt: excerpt, Chips: chipsFor(info.Fields)})
	}

	return bookTmpl.Execute(w, layoutData{
		Title: label,
		Page: struct {
			Label string
			Notes []noteItem
		}{label, notes},
	})
}

// renderSearch writes the page with the notes matching the q parameter.
func renderSearch(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
	query := strings.TrimSpace(r.URL.Query().Get("q"))

	items := []searchItem{}
	if query != "" {
		results, err := search.Find(ctx, query, "", listflags.Options{})
		if err != nil {
			return err
		}

		for _, res := range results {
			items = append(items, searchItem{RowID: res.RowID, UUID: res.UUID, Book: res.BookLabel, Snippet: highlight(res.Snippet)})
		}
	}

	title := "Search"
	if query != "" {
		title = query + " - Search"
	}

	return searchTmpl.Execute(w, layoutData{
		Title: title,
		Query: query,
		Page: struct {
			Query   string
			Results []searchItem
		}{query, items},
	})
}

// renderNote returns a function writing the page for a note, whose forms
// send token.
func renderNote(token string) pageFunc {
	return func(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
		return renderNotePage(ctx, w, r, token)
	}
}

// renderNotePage writes the page for a note.
func renderNotePage(ctx context.DnoteCtx, w io.Writer, r *http.Request, token string) error {
	d, err := getPageNote(ctx, "notes.uuid = ?", r.PathValue("uuid"))
	if err != nil {
		return err
	}
	d.Chips = chipsFor(d.Fields)
	d.Token = token

	body, err := markdown.Render(d.Raw)
	if err != nil {
		return err
	}
	d.Body = body

	// The JSON is the same as dnote view <id> --json.
	var buf bytes.Buffer
	if err := output.JSON(&buf, output.NewNoteJSON(database.NoteInfo{
		RowID:     d.RowID,
		BookLabel: d.Book,
		UUID:      d.UUID,
		Content:   d.Raw,
		AddedOn:   d.AddedOn,
		EditedOn:  d.EditedOn,
		Fields:    d.Fields,
	})); err != nil {
		return err
	}
	d.JSON = buf.String()

	return noteTmpl.Execute(w, layoutData{Title: fmt.Sprintf("Note %d in %s", d.RowID, d.Book), Page: d})
}

// pageFunc writes a page for a request.
type pageFunc func(ctx context.DnoteCtx, w io.Writer, r *http.Request) error

// servePage serves a page, or an error page if it fails.
func servePage(ctx context.DnoteCtx, render pageFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := render(ctx, &buf, r); err != nil {
			code := http.StatusInternalServerError
			if database.IsNotFound(err) {
				code = http.StatusNotFound
			} else if _, ok := err.(badRequest); ok {
				code = http.StatusBadRequest
			}
			http.Error(w, err.Error(), code)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(buf.Bytes())
	}
}

// newHandler serves books at /, a book at /books/<uuid>, search at
// /search, the about page at /about, field values at /fields, notes by
// field at /notes?where=key=value, and a note at /<uuid>. A note page's
// forms post to /<uuid>/fields to change its fields, with a token made for
// this handler, so that other sites can't change notes.
func newHandler(ctx context.DnoteCtx) http.Handler {
	token := newToken()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", servePage(ctx, renderBooks))
	mux.HandleFunc("GET /books/{uuid}", servePage(ctx, renderBook))
	mux.HandleFunc("GET /search", servePage(ctx, renderSearch))
	mux.HandleFunc("GET /about", servePage(ctx, renderAbout))
	mux.HandleFunc("GET /fields", servePage(ctx, renderFields))
	mux.HandleFunc("GET /notes", servePage(ctx, renderNotesWhere))
	mux.HandleFunc("GET /{uuid}", servePage(ctx, renderNote(token)))
	mux.HandleFunc("POST /{uuid}/fields", changeFields(ctx, token))

	return mux
}

// checkHost rejects requests whose Host header isn't host, to block DNS
// rebinding.
func checkHost(host string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}

		h.ServeHTTP(w, r)
	})
}

// serve serves notes on localhost and opens path in a browser until
// interrupted.
func serve(ctx context.DnoteCtx, w io.Writer, path string) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listening: %w", err)
	}

	srv := &http.Server{Handler: checkHost(ln.Addr().String(), newHandler(ctx))}
	sigCtx, stop := signal.NotifyContext(stdcontext.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-sigCtx.Done()
		srv.Close()
	}()

	url := fmt.Sprintf("http://%s%s", ln.Addr(), path)
	fmt.Fprintf(w, "serving at %s (press Ctrl+C to stop)\n", url)

	if err := openBrowser(url); err != nil {
		fmt.Fprintf(w, "could not open a browser: %s\n", err)
	}

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}

	return nil
}

// browseBooks serves notes and opens the list of books in a browser.
func browseBooks(ctx context.DnoteCtx, w io.Writer) error {
	return serve(ctx, w, "/")
}

// browseBook serves notes and opens the book with a label in a browser.
func browseBook(ctx context.DnoteCtx, w io.Writer, label string) error {
	uuid, err := getBookUUID(ctx, label)
	if err != nil {
		return err
	}

	return serve(ctx, w, "/books/"+uuid)
}

// browse serves notes and opens the note with noteRowID in a browser.
func browse(ctx context.DnoteCtx, w io.Writer, noteRowID int) error {
	d, err := getPageNote(ctx, "notes.rowid = ?", noteRowID)
	if err != nil {
		return err
	}

	return serve(ctx, w, "/"+d.UUID)
}
