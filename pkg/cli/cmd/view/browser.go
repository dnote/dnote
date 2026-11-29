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
	"strconv"
	"strings"
	"sync"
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
	Body     template.HTML
	JSON     string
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
.stopped { margin-bottom: 24px; padding: 10px 14px; border: 1px solid var(--border); border-radius: 8px; font-size: 14px; }
.stopped code { font: 13px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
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
<p id="stopped" class="stopped" hidden>The server stopped. Run <code>dnote view --browser</code> to start it again.</p>
<header>
<a href="/">dnote</a>
<form action="/search"><input type="search" name="q" value="{{.Query}}" placeholder="Search notes" aria-label="Search notes"></form>
</header>
<main>
{{template "page" .Page}}
</main>
<script>
const page = crypto.randomUUID();
let events;
addEventListener("pageshow", () => {
  const stopped = document.getElementById("stopped");
  events = new EventSource("/events?page=" + page);
  events.onopen = () => { stopped.hidden = true; };
  events.onerror = () => { stopped.hidden = false; };
});
addEventListener("pagehide", () => {
  events.close();
  navigator.sendBeacon("/closed?page=" + page);
});
</script>
{{if .Home}}<footer><a href="/about">About</a></footer>{{end}}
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

var bookTmpl = newPageTmpl(`<h1>{{.Label}}</h1>
{{if .Notes}}<ul class="list">
{{range .Notes}}<li><a href="/{{.UUID}}"><span class="mono muted">{{.RowID}}</span> {{or .Excerpt "(empty)"}}</a></li>
{{end}}</ul>{{else}}<p class="muted">No notes</p>{{end}}`)

var searchTmpl = newPageTmpl(`{{if .Query}}<h1>{{len .Results}} results for “{{.Query}}”</h1>
{{if .Results}}<ul class="list">
{{range .Results}}<li><a href="/{{.UUID}}"><span class="muted">{{.Book}}</span> <span class="mono muted">{{.RowID}}</span>
<div class="snippet">{{.Snippet}}</div></a></li>
{{end}}</ul>{{end}}{{else}}<h1>Search</h1>{{end}}`)

var noteTmpl = newPageTmpl(`<nav class="title" aria-label="Breadcrumb"><a href="/books/{{.BookUUID}}">{{.Book}}</a> <span class="muted">/ {{.RowID}}</span></nav>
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

	err := ctx.DB.QueryRow(`SELECT notes.rowid, notes.uuid, books.label, books.uuid, notes.added_on, notes.edited_on, notes.usn, notes.dirty, notes.body
		FROM notes
		INNER JOIN books ON books.uuid = notes.book_uuid
		WHERE `+where+` AND notes.deleted = false`, arg).
		Scan(&d.RowID, &d.UUID, &d.Book, &d.BookUUID, &d.AddedOn, &d.EditedOn, &d.USN, &d.Dirty, &d.Raw)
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
		notes = append(notes, noteItem{RowID: info.RowID, UUID: info.UUID, Excerpt: excerpt})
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

// renderNote writes the page for a note.
func renderNote(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
	d, err := getPageNote(ctx, "notes.uuid = ?", r.PathValue("uuid"))
	if err != nil {
		return err
	}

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
	})); err != nil {
		return err
	}
	d.JSON = buf.String()

	return noteTmpl.Execute(w, layoutData{Title: fmt.Sprintf("Note %d in %s", d.RowID, d.Book), Page: d})
}

// pageFunc writes a page for a request.
type pageFunc func(ctx context.DnoteCtx, w io.Writer, r *http.Request) error

var errorTmpl = newPageTmpl(`<h1>{{.}}</h1>`)

// servePage serves a page, or an error page if it fails.
func servePage(ctx context.DnoteCtx, render pageFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Keep pages out of the back/forward cache so going back loads them again.
		w.Header().Set("Cache-Control", "no-store")

		var buf bytes.Buffer
		if err := render(ctx, &buf, r); err != nil {
			code := http.StatusInternalServerError
			if database.IsNotFound(err) {
				code = http.StatusNotFound
			}

			buf.Reset()
			errorTmpl.Execute(&buf, layoutData{Title: http.StatusText(code), Page: err.Error()})
			w.WriteHeader(code)
		}

		w.Write(buf.Bytes())
	}
}

// loadTimeout is how long the server waits for a page it served to connect.
const loadTimeout = 10 * time.Second

// pages tracks the open pages and closes done when the last one closes.
type pages struct {
	mu sync.Mutex
	// open has a page's id as the key, and whether it is still open as the
	// value. A page that disconnects without closing, like a tab the browser
	// unloads to save memory, stays open.
	open map[string]bool
	// loads has when each page that was served but hasn't connected expires.
	loads   []time.Time
	timeout time.Duration
	stopped bool
	done    chan struct{}
}

func newPages(timeout time.Duration) *pages {
	return &pages{open: map[string]bool{}, timeout: timeout, done: make(chan struct{})}
}

// load records that a page was served.
func (p *pages) load() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.loads = append(p.loads, time.Now().Add(p.timeout))
	time.AfterFunc(p.timeout, func() {
		p.mu.Lock()
		defer p.mu.Unlock()

		p.check()
	})
}

// connect records that a page is open.
func (p *pages) connect(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.open[id]; !ok && len(p.loads) > 0 {
		p.loads = p.loads[1:]
	}
	p.open[id] = true
}

// close records that a page closed.
func (p *pages) close(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.open[id]; ok {
		p.open[id] = false
	}
	p.check()
}

// check closes done if a page has opened and none is open or loading. It
// must be called with mu held.
func (p *pages) check() {
	now := time.Now()
	for len(p.loads) > 0 && !p.loads[0].After(now) {
		p.loads = p.loads[1:]
	}

	if p.stopped || len(p.open) == 0 || len(p.loads) > 0 {
		return
	}
	for _, open := range p.open {
		if open {
			return
		}
	}

	p.stopped = true
	close(p.done)
}

// serveEvents keeps a connection open while a page is open, so the page can
// tell when the server stops.
func serveEvents(p *pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("page")
		if id == "" {
			http.Error(w, "missing page", http.StatusBadRequest)
			return
		}
		p.connect(id)

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		// The page reconnects after a second if the connection drops.
		fmt.Fprint(w, "retry: 1000\n\n")
		http.NewResponseController(w).Flush()

		<-r.Context().Done()
	}
}

// serveClosed records that a page closed.
func serveClosed(p *pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p.close(r.URL.Query().Get("page"))
		w.WriteHeader(http.StatusNoContent)
	}
}

// newHandler serves books at /, a book at /books/<uuid>, search at
// /search, the about page at /about, and a note at /<uuid>. Pages report
// that they are open at /events and closed at /closed.
func newHandler(ctx context.DnoteCtx, p *pages) http.Handler {
	page := func(render pageFunc) http.HandlerFunc {
		h := servePage(ctx, render)
		return func(w http.ResponseWriter, r *http.Request) {
			// Count only pages, not other requests like the favicon.
			if dest := r.Header.Get("Sec-Fetch-Dest"); dest == "" || dest == "document" {
				p.load()
			}
			h(w, r)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /events", serveEvents(p))
	mux.HandleFunc("POST /closed", serveClosed(p))
	mux.HandleFunc("GET /{$}", page(renderBooks))
	mux.HandleFunc("GET /books/{uuid}", page(renderBook))
	mux.HandleFunc("GET /search", page(renderSearch))
	mux.HandleFunc("GET /about", page(renderAbout))
	mux.HandleFunc("GET /{uuid}", page(renderNote))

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
// interrupted or every page is closed.
func serve(ctx context.DnoteCtx, w io.Writer, path string) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listening: %w", err)
	}

	p := newPages(loadTimeout)
	srv := &http.Server{Handler: checkHost(ln.Addr().String(), newHandler(ctx, p))}
	sigCtx, stop := signal.NotifyContext(stdcontext.Background(), os.Interrupt)
	defer stop()
	go func() {
		select {
		case <-sigCtx.Done():
		case <-p.done:
			fmt.Fprintln(w, "stopped")
		}
		srv.Close()
	}()

	url := fmt.Sprintf("http://%s%s", ln.Addr(), path)
	fmt.Fprintf(w, "serving at %s (close the page or press Ctrl+C to stop)\n", url)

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

// browse serves notes and opens the note with noteRowIDArg in a browser.
func browse(ctx context.DnoteCtx, w io.Writer, noteRowIDArg string) error {
	noteRowID, err := strconv.Atoi(noteRowIDArg)
	if err != nil {
		return fmt.Errorf("invalid rowid: %w", err)
	}

	d, err := getPageNote(ctx, "notes.rowid = ?", noteRowID)
	if err != nil {
		return err
	}

	return serve(ctx, w, "/"+d.UUID)
}
