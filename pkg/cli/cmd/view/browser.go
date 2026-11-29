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
	"time"
	"unicode/utf8"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/markdown"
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

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Note {{.RowID}} in {{.Book}}</title>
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
  max-width: 880px; margin: 0 auto; padding: 48px 20px;
  background: var(--bg); color: var(--text);
  font: 16px/1.65 ui-sans-serif, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  overflow-wrap: anywhere;
}
.fields { display: grid; grid-template-columns: max-content 1fr; gap: 4px 20px; margin: 0 0 32px; padding: 14px 16px; border: 1px solid var(--border); border-radius: 8px; font-size: 13px; }
.fields dt { color: var(--muted); }
.mono, .raw pre { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.muted { color: var(--muted); }
.raw { margin-top: 40px; padding-top: 20px; border-top: 1px solid var(--border); }
.raw summary { color: var(--muted); font-size: 13px; cursor: pointer; }
.raw pre { margin-top: 12px; padding: 14px 16px; border: 1px solid var(--border); border-radius: 8px; background: var(--code); font-size: 13px; line-height: 1.5; white-space: pre-wrap; }
.markdown > * + * { margin-top: 12px; }
.markdown h1, .markdown h2, .markdown h3, .markdown h4, .markdown h5, .markdown h6 { font-weight: 600; line-height: 1.3; }
.markdown h1 { font-size: 24px; }
.markdown h2 { font-size: 21px; }
.markdown h3 { font-size: 18px; }
.markdown h4, .markdown h5, .markdown h6 { font-size: 16px; }
.markdown ul, .markdown ol { padding-left: 24px; }
.markdown li + li { margin-top: 4px; }
.markdown li > input[type="checkbox"] { margin-right: 6px; }
.markdown a { color: inherit; }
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
<dl class="fields">
<dt>rowid</dt><dd class="mono">{{.RowID}}</dd>
<dt>uuid</dt><dd class="mono">{{.UUID}}</dd>
<dt>book</dt><dd>{{.Book}}</dd>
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
</body>
</html>
`))

// renderPage writes a note as an HTML page.
func renderPage(w io.Writer, d pageData) error {
	body, err := markdown.Render(d.Raw)
	if err != nil {
		return err
	}
	d.Body = body

	return pageTmpl.Execute(w, d)
}

// getPageNote returns the note matching where, with its sync fields.
func getPageNote(ctx context.DnoteCtx, where string, arg interface{}) (pageData, error) {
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

// newHandler serves the note with a uuid at /<uuid>.
func newHandler(render func(w io.Writer, uuid string) error) http.Handler {
	serve := func(w http.ResponseWriter, uuid string) {
		var buf bytes.Buffer
		if err := render(&buf, uuid); err != nil {
			code := http.StatusInternalServerError
			if database.IsNotFound(err) {
				code = http.StatusNotFound
			}
			http.Error(w, err.Error(), code)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(buf.Bytes())
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{uuid}", func(w http.ResponseWriter, r *http.Request) {
		serve(w, r.PathValue("uuid"))
	})

	return mux
}

// servePage serves notes on localhost and opens the note with uuid in a
// browser until interrupted.
func servePage(w io.Writer, uuid string, render func(io.Writer, string) error) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listening: %w", err)
	}

	srv := &http.Server{Handler: newHandler(render)}
	ctx, stop := signal.NotifyContext(stdcontext.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		srv.Close()
	}()

	url := fmt.Sprintf("http://%s/%s", ln.Addr(), uuid)
	fmt.Fprintf(w, "serving at %s (press Ctrl+C to stop)\n", url)

	if err := openBrowser(url); err != nil {
		fmt.Fprintf(w, "could not open a browser: %s\n", err)
	}

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}

	return nil
}

// noteRenderer returns a function that renders the note with a uuid as a page.
func noteRenderer(ctx context.DnoteCtx) func(io.Writer, string) error {
	return func(w io.Writer, uuid string) error {
		d, err := getPageNote(ctx, "notes.uuid = ?", uuid)
		if err != nil {
			return err
		}

		return renderPage(w, d)
	}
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

	return servePage(w, d.UUID, noteRenderer(ctx))
}
