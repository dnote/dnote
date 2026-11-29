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
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/context"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/views"
	"github.com/gorilla/mux"
	"github.com/pkg/errors"
)

// homeListLimit is the number of books listed on the home page before
// "and N more".
const homeListLimit = 20

// notesPageSize is the number of notes on each page of the notes list.
const notesPageSize = 20

// notePreviewLength is the maximum number of runes in a note preview.
const notePreviewLength = 200

// noteTitleLength is the maximum number of runes of a note in the page title.
const noteTitleLength = 60

// NewHome creates a new Home controller.
// It panics if the necessary templates are not parsed.
func NewHome(app *app.App, viewEngine *views.Engine) *Home {
	return &Home{
		IndexView: viewEngine.NewView(app,
			views.Config{Title: "Home", Layout: "base", HeaderTemplate: "navbar"},
			"home/index",
		),
		StatsView: viewEngine.NewView(app,
			views.Config{Title: "Stats", Layout: "base", HeaderTemplate: "navbar"},
			"stats/index",
		),
		NotFoundView: newNotFoundView(app, viewEngine),
		app:          app,
	}
}

// Home is a controller for the home page.
type Home struct {
	IndexView    *views.View
	StatsView    *views.View
	NotFoundView *views.View
	app          *app.App
}

// noteItem is a note in a list of notes.
type noteItem struct {
	UUID    string
	Preview string
	// PreviewHTML is the search snippet with matches marked, if searching.
	PreviewHTML template.HTML
	BookUUID    string
	BookLabel   string
	AddedAt     time.Time
}

func newNoteItem(uuid, body, bookUUID, bookLabel string, addedOn int64) noteItem {
	return noteItem{
		UUID:      uuid,
		Preview:   notePreview(body, notePreviewLength),
		BookUUID:  bookUUID,
		BookLabel: bookLabel,
		AddedAt:   time.Unix(0, addedOn),
	}
}

// Stats renders the user's stats.
func (h *Home) Stats(w http.ResponseWriter, r *http.Request) {
	vd := views.Data{}

	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", h.StatsView, vd)
		return
	}

	stats, err := h.app.GetUserStats(user.ID)
	if err != nil {
		handleHTMLError(w, r, err, "getting user stats", h.StatsView, vd)
		return
	}

	vd.Yield = map[string]interface{}{
		"NoteCount":      formatCount(stats.NoteCount),
		"BookCount":      formatCount(stats.BookCount),
		"RecentAddCount": formatCount(stats.RecentAddCount),
		"LastChangedAt":  stats.LastChangedAt,
	}

	h.StatsView.Render(w, r, &vd, http.StatusOK)
}

// Index renders the home page. With a book query, it lists every note in
// that book.
func (h *Home) Index(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, "")
}

// Note renders the home page with a note in place of the recent notes.
func (h *Home) Note(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, mux.Vars(r)["noteUUID"])
}

func (h *Home) render(w http.ResponseWriter, r *http.Request, noteUUID string) {
	vd := views.Data{}

	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", h.IndexView, vd)
		return
	}

	books, err := h.app.GetBookStats(user.ID, 0)
	if err != nil {
		handleHTMLError(w, r, err, "getting books", h.IndexView, vd)
		return
	}
	topBooks, moreBooks := splitBooks(books)

	vd.Yield = map[string]interface{}{
		"IsEmpty":     len(books) == 0,
		"TopBooks":    topBooks,
		"MoreBooks":   moreBooks,
		"APIEndpoint": h.app.BaseURL + "/api",
	}

	q := r.URL.Query()

	// A book query lists the notes in the book. On a note, the book and page
	// queries are the list to go back to.
	var currentBook *app.BookStat
	if bookUUID := q.Get("book"); bookUUID != "" {
		currentBook = findBook(books, bookUUID)
		if currentBook == nil {
			h.NotFoundView.Render(w, r, nil, http.StatusNotFound)
			return
		}
	}

	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 {
		page = 1
	}

	search := strings.TrimSpace(q.Get("q"))

	listQuery := url.Values{}
	if currentBook != nil {
		listQuery.Set("book", currentBook.UUID)
	}
	if search != "" {
		listQuery.Set("q", search)
	}
	if page > 1 {
		listQuery.Set("page", strconv.Itoa(page))
	}

	// The list header shows the book and search on both the list and a note.
	var bookUUID string
	if currentBook != nil {
		bookUUID = currentBook.UUID
		vd.Yield["ListBook"] = currentBook
		vd.Yield["ClearBookURL"] = "/" + queryString(url.Values{"q": {search}})
	}
	vd.Yield["ListHeading"] = "Recent notes"
	if search != "" {
		vd.Yield["Search"] = search
		vd.Yield["ClearSearchURL"] = "/" + queryString(url.Values{"book": {bookUUID}})
		vd.Yield["ListHeading"] = "Search results"
	}

	if noteUUID != "" {
		note, err := getNote(h.app, *user, getNoteParams{UUID: noteUUID})
		if errors.Cause(err) == app.ErrNotFound {
			h.NotFoundView.Render(w, r, nil, http.StatusNotFound)
			return
		}
		if err != nil {
			handleHTMLError(w, r, err, "getting note", h.IndexView, vd)
			return
		}

		bodyHTML, err := renderMarkdown(note.Body)
		if err != nil {
			handleHTMLError(w, r, err, "rendering note", h.IndexView, vd)
			return
		}

		vd.Title = notePreview(strings.TrimLeft(note.Body, "# "), noteTitleLength)
		vd.Yield["Note"] = note
		vd.Yield["NoteHTML"] = bodyHTML
		vd.Yield["NoteAddedAt"] = time.Unix(0, note.AddedOn)
		vd.Yield["CurrentBook"] = findBook(books, note.Book.UUID)
		vd.Yield["BackURL"] = "/" + queryString(listQuery)

		h.IndexView.Render(w, r, &vd, http.StatusOK)
		return
	}

	vd.Yield["CurrentBook"] = currentBook
	vd.Title = listTitle(currentBook, search, page)

	var recentNotes []database.Note
	var total int64
	if search != "" {
		p := app.GetNotesParams{Search: escapeSearchQuery(search), Page: page, PerPage: notesPageSize}
		if currentBook != nil {
			p.Books = []string{currentBook.Label}
		}

		res, err := h.app.GetNotes(user.ID, p)
		if err != nil {
			handleHTMLError(w, r, err, "searching notes", h.IndexView, vd)
			return
		}
		recentNotes = res.Notes
		total = res.Total
		vd.Yield["SearchTotal"] = res.Total
		vd.Yield["ListHeading"] = fmt.Sprintf("%d results", res.Total)
		if res.Total == 1 {
			vd.Yield["ListHeading"] = "1 result"
		}
	} else {
		recentNotes, err = h.app.GetRecentNotes(user.ID, bookUUID, (page-1)*notesPageSize, notesPageSize)
		if err != nil {
			handleHTMLError(w, r, err, "getting notes", h.IndexView, vd)
			return
		}

		if currentBook != nil {
			total = currentBook.NoteCount
		} else {
			for _, b := range books {
				total += b.NoteCount
			}
		}
	}
	pageCount := int((total + notesPageSize - 1) / notesPageSize)

	pageURL := func(n int) string {
		q := url.Values{}
		for k, v := range listQuery {
			q[k] = v
		}
		q.Del("page")
		if n > 1 {
			q.Set("page", strconv.Itoa(n))
		}
		return "/" + queryString(q)
	}
	vd.Yield["Page"] = page
	vd.Yield["PageCount"] = pageCount
	if page > 1 {
		vd.Yield["PrevPageURL"] = pageURL(page - 1)
	}
	if page < pageCount {
		vd.Yield["NextPageURL"] = pageURL(page + 1)
	}

	notes := make([]noteItem, 0, len(recentNotes))
	for _, n := range recentNotes {
		item := newNoteItem(n.UUID, n.Body, n.Book.UUID, n.Book.Label, n.AddedOn)
		if search != "" {
			item.PreviewHTML = searchPreview(n.Body)
		}
		notes = append(notes, item)
	}
	vd.Yield["RecentNotes"] = notes
	vd.Yield["NoteQuery"] = queryString(listQuery)

	h.IndexView.Render(w, r, &vd, http.StatusOK)
}

// listTitle returns the page title for a list of notes.
func listTitle(book *app.BookStat, search string, page int) string {
	var title string
	switch {
	case search != "" && book != nil:
		title = fmt.Sprintf("Search: %s in %s", search, book.Label)
	case search != "":
		title = "Search: " + search
	case book != nil:
		title = book.Label
	default:
		title = "Home"
	}
	if page > 1 {
		title += fmt.Sprintf(", page %d", page)
	}

	return title
}

// searchPreview returns a search snippet as HTML, with the matches marked.
func searchPreview(snippet string) template.HTML {
	var b strings.Builder
	for i, part := range strings.Split(snippet, "<dnotehl>") {
		if i == 0 {
			b.WriteString(html.EscapeString(part))
			continue
		}

		match, rest, _ := strings.Cut(part, "</dnotehl>")
		b.WriteString("<mark>" + html.EscapeString(match) + "</mark>")
		b.WriteString(html.EscapeString(rest))
	}

	return template.HTML(strings.Join(strings.Fields(b.String()), " "))
}

// queryString returns the encoded query with a leading "?", leaving out
// empty values. It returns "" if nothing is left.
func queryString(q url.Values) string {
	ret := url.Values{}
	for k, vs := range q {
		for _, v := range vs {
			if v != "" {
				ret.Add(k, v)
			}
		}
	}
	if len(ret) == 0 {
		return ""
	}

	return "?" + ret.Encode()
}

// findBook returns the book with the given uuid, or nil if there is none.
func findBook(books []app.BookStat, uuid string) *app.BookStat {
	for i := range books {
		if books[i].UUID == uuid {
			return &books[i]
		}
	}

	return nil
}

// splitBooks splits books into the ones shown in the books card and the ones
// shown when it is expanded.
func splitBooks(books []app.BookStat) ([]app.BookStat, []app.BookStat) {
	if len(books) <= homeListLimit {
		return books, nil
	}

	return books[:homeListLimit], books[homeListLimit:]
}

// notePreview returns the note body as a single line of at most maxRunes runes.
func notePreview(body string, maxRunes int) string {
	s := strings.Join(strings.Fields(body), " ")

	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}

	return strings.TrimSpace(string(r[:maxRunes])) + "…"
}

// formatCount formats n with thousands separators.
func formatCount(n int64) string {
	if n < 0 {
		return "-" + formatCount(-n)
	}

	s := strconv.FormatInt(n, 10)

	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}

	return b.String()
}
