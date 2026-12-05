/* Copyright 2025 Dnote Authors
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

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/assets"
	"github.com/dnote/dnote/pkg/server/database"
	mw "github.com/dnote/dnote/pkg/server/middleware"
	"github.com/gorilla/mux"
)

// Route represents a single route
type Route struct {
	Method    string
	Pattern   string
	Handler   http.HandlerFunc
	RateLimit bool
}

// RouteConfig is the configuration for routes
type RouteConfig struct {
	Controllers *Controllers
	WebRoutes   []Route
	APIRoutes   []Route
}

// NewWebRoutes returns a new web routes
func NewWebRoutes(a *app.App, c *Controllers) []Route {
	redirectGuest := &mw.AuthParams{RedirectGuestsToLogin: true}

	ret := []Route{
		{"GET", "/", mw.Auth(a.DB, c.Home.Index, redirectGuest), true},
		{"GET", "/settings", mw.Auth(a.DB, c.Users.Settings, redirectGuest), true},
		{"GET", "/about", mw.Auth(a.DB, c.Users.About, redirectGuest), true},
		{"GET", "/login", mw.GuestOnly(a.DB, c.Users.NewLogin), true},
		{"POST", "/login", mw.GuestOnly(a.DB, c.Users.Login), true},
		{"POST", "/logout", c.Users.Logout, true},

		{"GET", "/password-reset", c.Users.PasswordResetView.ServeHTTP, true},
		{"PATCH", "/password-reset", c.Users.PasswordReset, true},
		{"GET", "/password-reset/{token}", c.Users.PasswordResetConfirm, true},
		{"POST", "/reset-token", c.Users.CreateResetToken, true},
		{"PATCH", "/account/profile", mw.Auth(a.DB, c.Users.ProfileUpdate, nil), true},
		{"PATCH", "/account/password", mw.Auth(a.DB, c.Users.PasswordUpdate, nil), true},

		{"GET", "/settings/tokens", mw.Auth(a.DB, c.Tokens.Index, redirectGuest), true},
		{"POST", "/settings/tokens", mw.Auth(a.DB, c.Tokens.Create, nil), true},
		{"DELETE", "/settings/tokens/{tokenID}", mw.Auth(a.DB, c.Tokens.Delete, nil), true},
		{"GET", "/settings/sessions", mw.Auth(a.DB, c.Sessions.Index, redirectGuest), true},
		{"DELETE", "/settings/sessions/{sessionID}", mw.Auth(a.DB, c.Sessions.Delete, nil), true},
		{"GET", "/docs", mw.Auth(a.DB, c.Static.Docs, &mw.AuthParams{AllowGuests: true}), true},
		{"GET", "/health", c.Health.Index, true},
	}

	if !a.DisableRegistration {
		ret = append(ret, Route{"GET", "/join", c.Users.New, true})
		ret = append(ret, Route{"POST", "/join", c.Users.Create, true})
	}

	return ret
}

// NewAPIRoutes returns a new api routes
func NewAPIRoutes(a *app.App, c *Controllers) []Route {
	scopes := func(s ...string) *mw.AuthParams {
		return &mw.AuthParams{APITokenScopes: s}
	}
	syncScopes := scopes(database.ScopeReadNote, database.ScopeReadBook)

	return []Route{
		// v3
		{"GET", "/v3/sync/fragment", mw.Auth(a.DB, c.Sync.GetSyncFragment, syncScopes), false},
		{"GET", "/v3/sync/state", mw.Auth(a.DB, c.Sync.GetSyncState, syncScopes), false},
		{"POST", "/v3/signin", c.Users.V3Login, true},
		{"POST", "/v3/signout", c.Users.V3Logout, true},
		{"OPTIONS", "/v3/signout", c.Users.logoutOptions, true},
		{"GET", "/v3/notes", mw.Auth(a.DB, c.Notes.V3Index, scopes(database.ScopeReadNote)), true},
		{"GET", "/v3/notes/{noteUUID}", mw.Auth(a.DB, c.Notes.V3Show, scopes(database.ScopeReadNote)), true},
		{"POST", "/v3/notes", mw.Auth(a.DB, c.Notes.V3Create, scopes(database.ScopeAddNote)), true},
		{"DELETE", "/v3/notes/{noteUUID}", mw.Auth(a.DB, c.Notes.V3Delete, scopes(database.ScopeRemoveNote)), true},
		{"PATCH", "/v3/notes/{noteUUID}", mw.Auth(a.DB, c.Notes.V3Update, scopes(database.ScopeEditNote)), true},
		{"OPTIONS", "/v3/notes", c.Notes.IndexOptions, true},
		{"GET", "/v3/books", mw.Auth(a.DB, c.Books.V3Index, scopes(database.ScopeReadBook)), true},
		{"GET", "/v3/books/{bookUUID}", mw.Auth(a.DB, c.Books.V3Show, scopes(database.ScopeReadBook)), true},
		{"POST", "/v3/books", mw.Auth(a.DB, c.Books.V3Create, scopes(database.ScopeAddBook)), true},
		{"PATCH", "/v3/books/{bookUUID}", mw.Auth(a.DB, c.Books.V3Update, scopes(database.ScopeEditBook)), true},
		{"DELETE", "/v3/books/{bookUUID}", mw.Auth(a.DB, c.Books.V3Delete, scopes(database.ScopeRemoveBook, database.ScopeRemoveNote)), true},
		{"OPTIONS", "/v3/books", c.Books.IndexOptions, true},
		{"GET", "/v3/workspaces", mw.Auth(a.DB, c.Workspaces.V3Index, scopes(database.ScopeReadBook)), true},
		{"POST", "/v3/workspaces", mw.Auth(a.DB, c.Workspaces.V3Create, scopes(database.ScopeAddBook)), true},
		{"DELETE", "/v3/workspaces/{workspaceUUID}", mw.Auth(a.DB, c.Workspaces.V3Delete, scopes(database.ScopeRemoveBook, database.ScopeRemoveNote)), true},

		// MCP authenticates with API tokens and checks scopes for each tool.
		{"POST", "/mcp", c.MCP.Handle, true},
		{"GET", "/mcp", c.MCP.Get, true},
	}
}

func registerRoutes(router *mux.Router, wrapper mw.Middleware, app *app.App, routes []Route) {
	for _, route := range routes {
		wrappedHandler := wrapper(route.Handler, app, route.RateLimit)

		router.
			Handle(route.Pattern, wrappedHandler).
			Methods(route.Method)
	}
}

// NewRouter creates and returns a new router
func NewRouter(app *app.App, rc RouteConfig) (http.Handler, error) {
	if err := app.Validate(); err != nil {
		return nil, fmt.Errorf("validating the app parameters: %w", err)
	}

	router := mux.NewRouter().StrictSlash(true)

	webRouter := router.PathPrefix("/").Subrouter()
	apiRouter := router.PathPrefix("/api").Subrouter()
	registerRoutes(webRouter, mw.WebMw, app, rc.WebRoutes)
	registerRoutes(apiRouter, mw.APIMw, app, rc.APIRoutes)

	router.PathPrefix("/api/v1").Handler(mw.ApplyLimit(mw.NotSupported, true))
	router.PathPrefix("/api/v2").Handler(mw.ApplyLimit(mw.NotSupported, true))

	// static
	staticFs, err := assets.GetStaticFS()
	if err != nil {
		return nil, fmt.Errorf("getting the filesystem for static files: %w", err)
	}

	staticHandler := http.StripPrefix("/static/", http.FileServer(http.FS(staticFs)))
	router.PathPrefix("/static/").Handler(staticHandler)

	router.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("User-agent: *\nAllow: /"))
	})

	// catch-all
	router.PathPrefix("/").HandlerFunc(rc.Controllers.Static.NotFound)

	return mw.Global(router), nil
}
