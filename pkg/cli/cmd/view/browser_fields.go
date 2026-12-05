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
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/cli/search"
	"github.com/dnote/dnote/pkg/fields"
)

// fieldChip is a field of a note, shown as a key with its values.
type fieldChip struct {
	Key    string
	IsList bool
	Values []chipValue
}

// chipValue is a value of a field, linking to the notes with the same value.
type chipValue struct {
	Value string
	URL   string
	// Count is the number of notes with the value, on the fields page.
	Count int
}

// whereURL returns the page listing the notes whose field key has value.
func whereURL(key, value string) string {
	return "/notes?" + url.Values{"where": {key + "=" + value}}.Encode()
}

// chipsFor returns the fields stored as JSON as chips. Fields that can't be
// parsed show nothing.
func chipsFor(s string) []fieldChip {
	f, err := fields.Parse(s)
	if err != nil {
		return nil
	}

	ret := []fieldChip{}
	for _, k := range f.Keys() {
		v := f[k]
		items := []string{v.Str()}
		if v.IsList() {
			items = v.Items()
		}

		c := fieldChip{Key: k, IsList: v.IsList()}
		for _, item := range items {
			c.Values = append(c.Values, chipValue{Value: item, URL: whereURL(k, item)})
		}
		ret = append(ret, c)
	}

	return ret
}

// chipsTmpl shows the chips of .Chips. With .Token, each value has a button
// that removes it.
const chipsTmpl = `{{define "chips"}}{{$token := .Token}}{{$uuid := .UUID}}{{range .Chips}}{{$chip := .}}<span class="chip"><span class="chip-key">{{.Key}}</span>{{range .Values}} <a class="chip-value" href="{{.URL}}">{{.Value}}</a>{{if $token}}<form class="chip-remove" method="post" action="/{{$uuid}}/fields"><input type="hidden" name="token" value="{{$token}}">{{if $chip.IsList}}<input type="hidden" name="op" value="remove"><input type="hidden" name="field" value="{{$chip.Key}}={{.Value}}">{{else}}<input type="hidden" name="op" value="unset"><input type="hidden" name="field" value="{{$chip.Key}}">{{end}}<button type="submit" title="Remove {{$chip.Key}}: {{.Value}}" aria-label="Remove {{$chip.Key}}: {{.Value}}">×</button></form>{{end}}{{end}}</span> {{end}}{{end}}`

// noteListItem is a note in a list of notes with its fields.
type noteListItem struct {
	RowID   int
	UUID    string
	Book    string
	Excerpt string
	Chips   []fieldChip
	// Token is empty: lists don't edit fields.
	Token string
}

var notesWhereTmpl = newPageTmpl(chipsTmpl + `<h1>Notes where {{.Where}}</h1>
{{if .Notes}}<ul class="list">
{{range .Notes}}<li><a href="/{{.UUID}}"><span class="muted">{{.Book}}</span> <span class="mono muted">{{.RowID}}</span> {{or .Excerpt "(empty)"}}</a>
<div class="chips">{{template "chips" .}}</div></li>
{{end}}</ul>{{else}}<p class="muted">No notes</p>{{end}}`)

var fieldsTmpl = newPageTmpl(`<h1>Fields</h1>
{{if .}}<dl class="fields">
{{range .}}<dt>{{.Key}}</dt><dd>{{range .Values}}<a class="chip-value" href="{{.URL}}">{{.Value}}</a> <span class="muted">{{.Count}}</span> {{end}}</dd>
{{end}}</dl>{{else}}<p class="muted">No notes have fields. Add them with <code>dnote edit &lt;id&gt; --set key=value</code>.</p>{{end}}`)

// renderNotesWhere writes the page listing the notes matching the where
// parameters, newest first.
func renderNotesWhere(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
	where, err := fields.ParseConditions(r.URL.Query()["where"])
	if err != nil {
		return badRequest{err}
	}
	if len(where) == 0 {
		return badRequest{fmt.Errorf("give at least one where parameter, like where=status=ready")}
	}

	results, err := search.FindByFields(ctx, "", listflags.Options{Where: where, Sort: listflags.SortNewest})
	if err != nil {
		return err
	}

	notes := []noteListItem{}
	for _, res := range results {
		excerpt, _ := formatBody(res.Content)
		notes = append(notes, noteListItem{RowID: res.RowID, UUID: res.UUID, Book: res.BookLabel, Excerpt: excerpt, Chips: chipsFor(res.Fields)})
	}

	var conds []string
	for _, c := range where {
		conds = append(conds, c.String())
	}
	title := strings.Join(conds, ", ")

	return notesWhereTmpl.Execute(w, layoutData{
		Title: title,
		Page: struct {
			Where string
			Notes []noteListItem
		}{title, notes},
	})
}

// renderFields writes the page listing the field values in use.
func renderFields(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
	counts, err := queryFieldValues(ctx, "", nil)
	if err != nil {
		return err
	}

	chips := []fieldChip{}
	for _, c := range counts {
		if len(chips) == 0 || chips[len(chips)-1].Key != c.key {
			chips = append(chips, fieldChip{Key: c.key})
		}
		last := &chips[len(chips)-1]
		last.Values = append(last.Values, chipValue{Value: c.value, URL: whereURL(c.key, c.value), Count: c.count})
	}

	return fieldsTmpl.Execute(w, layoutData{Title: "Fields", Page: chips})
}

// badRequest is an error caused by the request, served as 400.
type badRequest struct{ err error }

func (e badRequest) Error() string { return e.err.Error() }
func (e badRequest) Unwrap() error { return e.err }

// newToken returns a random token that a form must send back to change data.
func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Errorf("generating a token: %w", err))
	}

	return hex.EncodeToString(b)
}

// sameOrigin reports whether a request comes from a page of this server.
// Browsers send Origin with form posts, and Sec-Fetch-Site in recent ones.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		return false
	}

	return true
}

// fieldsPatch returns the change a field form asks for.
func fieldsPatch(op, field string) (fields.Patch, error) {
	field = strings.TrimSpace(field)

	var pf fields.PatchFlags
	switch op {
	case "set":
		pf.Set = []string{field}
	case "unset":
		pf.Unset = []string{field}
	case "add":
		pf.Add = []string{field}
	case "remove":
		pf.Remove = []string{field}
	default:
		return fields.Patch{}, fmt.Errorf("unknown operation %q", op)
	}

	return pf.Patch()
}

// changeFields changes the fields of the note with uuid, as a field form
// asks, and redirects to the note. It needs the page's token.
func changeFields(ctx context.DnoteCtx, token string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !sameOrigin(r) || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("token")), []byte(token)) != 1 {
			http.Error(w, "invalid token: reload the page and try again", http.StatusForbidden)
			return
		}

		patch, err := fieldsPatch(r.PostForm.Get("op"), r.PostForm.Get("field"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		uuid := r.PathValue("uuid")
		if err := updateFields(ctx, uuid, patch); err != nil {
			code := http.StatusInternalServerError
			if database.IsNotFound(err) {
				code = http.StatusNotFound
			} else if _, ok := err.(badRequest); ok {
				code = http.StatusBadRequest
			}
			http.Error(w, err.Error(), code)
			return
		}

		http.Redirect(w, r, "/"+uuid, http.StatusSeeOther)
	}
}

// updateFields applies a patch to the fields of the note with uuid.
func updateFields(ctx context.DnoteCtx, uuid string, patch fields.Patch) error {
	tx, err := ctx.DB.Begin()
	if err != nil {
		return fmt.Errorf("beginning a transaction: %w", err)
	}

	var rowID int
	err = tx.QueryRow("SELECT rowid FROM notes WHERE uuid = ? AND deleted = false", uuid).Scan(&rowID)
	if err == sql.ErrNoRows {
		tx.Rollback()
		return database.NotFoundf("note %s not found", uuid)
	} else if err != nil {
		tx.Rollback()
		return fmt.Errorf("finding the note: %w", err)
	}

	if err := database.UpdateNoteFields(tx, ctx.Clock, rowID, patch); err != nil {
		tx.Rollback()
		return badRequest{err}
	}

	return tx.Commit()
}
