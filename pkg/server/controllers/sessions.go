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
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/context"
	mw "github.com/dnote/dnote/pkg/server/middleware"
	"github.com/dnote/dnote/pkg/server/views"
	"github.com/gorilla/mux"
)

// NewSessions creates a new Sessions controller.
// It panics if the necessary templates are not parsed.
func NewSessions(app *app.App, viewEngine *views.Engine) *Sessions {
	return &Sessions{
		IndexView: viewEngine.NewView(app,
			views.Config{Title: "Sessions", Layout: "base", HeaderTemplate: "navbar"},
			"sessions/index",
		),
		app: app,
	}
}

// Sessions is a controller for the user's login sessions.
type Sessions struct {
	IndexView *views.View
	app       *app.App
}

// sessionItem is a session shown on the sessions page.
type sessionItem struct {
	ID         int
	Device     string
	UserAgent  string
	IPAddress  string
	CreatedAt  time.Time
	LastUsedAt time.Time
	Current    bool
}

// Index renders the user's sessions.
func (s *Sessions) Index(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", s.IndexView, views.Data{})
		return
	}

	currentKey, err := GetCredential(r)
	if err != nil {
		handleHTMLError(w, r, err, "getting credential", s.IndexView, views.Data{})
		return
	}

	sessions, err := s.app.ListSessions(user.ID)
	if err != nil {
		handleHTMLError(w, r, err, "listing sessions", s.IndexView, views.Data{})
		return
	}

	items := make([]sessionItem, 0, len(sessions))
	for _, session := range sessions {
		items = append(items, sessionItem{
			ID:         session.ID,
			Device:     describeUserAgent(session.UserAgent),
			UserAgent:  session.UserAgent,
			IPAddress:  session.IPAddress,
			CreatedAt:  session.CreatedAt,
			LastUsedAt: session.LastUsedAt,
			Current:    session.Key == currentKey,
		})
	}

	vd := views.Data{Yield: map[string]any{"Sessions": items}}
	s.IndexView.Render(w, r, &vd, http.StatusOK)
}

// Delete signs out one of the user's sessions.
func (s *Sessions) Delete(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", s.IndexView, views.Data{})
		return
	}

	sessionID, err := strconv.Atoi(mux.Vars(r)["sessionID"])
	if err != nil {
		handleHTMLError(w, r, app.ErrNotFound, "parsing session id", s.IndexView, views.Data{})
		return
	}

	currentKey, err := GetCredential(r)
	if err != nil {
		handleHTMLError(w, r, err, "getting credential", s.IndexView, views.Data{})
		return
	}

	session, err := s.app.DeleteUserSession(user.ID, sessionID)
	if err != nil {
		if errors.Is(err, app.ErrNotFound) {
			views.RedirectAlert(w, r, "/settings/sessions", http.StatusFound, views.Alert{
				Level:   views.AlertLvlError,
				Message: "Session not found.",
			})
			return
		}

		handleHTMLError(w, r, err, "deleting session", s.IndexView, views.Data{})
		return
	}

	if session.Key == currentKey {
		unsetSessionCookie(w)
		setNewTokenCookie(w, r, "", -1)
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}

	views.RedirectAlert(w, r, "/settings/sessions", http.StatusFound, views.Alert{
		Level:   views.AlertLvlSuccess,
		Message: "Session signed out.",
	})
}

// clientIP returns the IP address of the request without the port.
func clientIP(r *http.Request) string {
	ip := strings.TrimSpace(mw.LookupIP(r))
	if host, _, err := net.SplitHostPort(ip); err == nil {
		return host
	}

	return ip
}

// describeUserAgent returns a short name for the browser and system in a user agent.
func describeUserAgent(ua string) string {
	if ua == "" {
		return "Unknown device"
	}
	if strings.HasPrefix(ua, "Go-http-client") {
		return "dnote CLI"
	}

	var browser string
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "Firefox/"), strings.Contains(ua, "FxiOS/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}

	var system string
	switch {
	case strings.Contains(ua, "iPhone"):
		system = "iPhone"
	case strings.Contains(ua, "iPad"):
		system = "iPad"
	case strings.Contains(ua, "Android"):
		system = "Android"
	case strings.Contains(ua, "Windows"):
		system = "Windows"
	case strings.Contains(ua, "Mac OS X"):
		system = "macOS"
	case strings.Contains(ua, "CrOS"):
		system = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		system = "Linux"
	}

	switch {
	case browser != "" && system != "":
		return browser + " on " + system
	case browser != "":
		return browser
	case system != "":
		return system
	}

	return "Unknown device"
}
