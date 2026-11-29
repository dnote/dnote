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
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/context"
	"github.com/dnote/dnote/pkg/server/views"
)

// homeListLimit is the number of books and notes listed on the home page.
const homeListLimit = 6

// notePreviewLength is the maximum number of runes in a note preview.
const notePreviewLength = 200

// NewHome creates a new Home controller.
// It panics if the necessary templates are not parsed.
func NewHome(app *app.App, viewEngine *views.Engine) *Home {
	return &Home{
		IndexView: viewEngine.NewView(app,
			views.Config{Title: "Home", Layout: "base", HeaderTemplate: "navbar"},
			"home/index",
		),
		app: app,
	}
}

// Home is a controller for the home page.
type Home struct {
	IndexView *views.View
	app       *app.App
}

type homeNote struct {
	Preview   string
	BookLabel string
	AddedAt   time.Time
}

// Index renders the home page with the user's stats.
func (h *Home) Index(w http.ResponseWriter, r *http.Request) {
	vd := views.Data{}

	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", h.IndexView, vd)
		return
	}

	stats, err := h.app.GetUserStats(user.ID, homeListLimit)
	if err != nil {
		handleHTMLError(w, r, err, "getting user stats", h.IndexView, vd)
		return
	}

	tokenCount, err := h.app.CountAPITokens(user.ID)
	if err != nil {
		handleHTMLError(w, r, err, "counting API tokens", h.IndexView, vd)
		return
	}

	notes := make([]homeNote, 0, len(stats.RecentNotes))
	for _, n := range stats.RecentNotes {
		notes = append(notes, homeNote{
			Preview:   notePreview(n.Body, notePreviewLength),
			BookLabel: n.Book.Label,
			AddedAt:   time.Unix(0, n.AddedOn),
		})
	}

	vd.Yield = map[string]interface{}{
		"NoteCount":      formatCount(stats.NoteCount),
		"BookCount":      formatCount(stats.BookCount),
		"RecentAddCount": formatCount(stats.RecentAddCount),
		"LastChangedAt":  stats.LastChangedAt,
		"IsEmpty":        stats.NoteCount == 0 && stats.BookCount == 0,
		"TopBooks":       stats.TopBooks,
		"MoreBookCount":  stats.BookCount - int64(len(stats.TopBooks)),
		"RecentNotes":    notes,
		"APIEndpoint":    h.app.BaseURL + "/api",
		"APITokenCount":  tokenCount,
	}

	h.IndexView.Render(w, r, &vd, http.StatusOK)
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
