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
	"net/http"
	"strconv"
	"strings"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/context"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/views"
	"github.com/gorilla/mux"
)

var tokenHelpers = map[string]any{
	"list": func(items ...string) []string {
		return items
	},
}

// NewTokens creates a new Tokens controller.
// It panics if the necessary templates are not parsed.
func NewTokens(app *app.App, viewEngine *views.Engine) *Tokens {
	return &Tokens{
		IndexView: viewEngine.NewView(app,
			views.Config{Title: "API tokens", Layout: "base", HelperFuncs: tokenHelpers, HeaderTemplate: "navbar"},
			"tokens/index",
		),
		app: app,
	}
}

// Tokens is a controller for API tokens.
type Tokens struct {
	IndexView *views.View
	app       *app.App
}

type createTokenForm struct {
	Name   string   `schema:"name"`
	Scopes []string `schema:"scopes"`
	// ExpiresIn is the number of days until the token expires, or 0 for never.
	ExpiresIn int `schema:"expires_in"`
	// Workspace is the uuid of the only workspace the token works in, or
	// empty for all.
	Workspace string `schema:"workspace"`
}

// render renders the token page. newToken is the value of a token that was
// just created, or an empty string.
func (t *Tokens) render(w http.ResponseWriter, r *http.Request, vd views.Data, user *database.User, newToken string, statusCode int) {
	tokens, err := t.app.ListAPITokens(user.ID)
	if err != nil {
		handleHTMLError(w, r, err, "listing API tokens", t.IndexView, views.Data{})
		return
	}

	workspaces, err := t.app.GetWorkspaces(user.ID)
	if err != nil {
		handleHTMLError(w, r, err, "listing workspaces", t.IndexView, views.Data{})
		return
	}
	names := map[int]string{}
	for _, ws := range workspaces {
		names[ws.ID] = ws.Name
	}
	tokenWorkspaces := map[int]string{}
	for _, token := range tokens {
		if token.WorkspaceID != nil {
			tokenWorkspaces[token.ID] = names[*token.WorkspaceID]
		}
	}

	if vd.Yield == nil {
		vd.Yield = map[string]any{}
	}
	vd.Yield["Tokens"] = tokens
	vd.Yield["Workspaces"] = workspaces
	vd.Yield["TokenWorkspaces"] = tokenWorkspaces
	vd.Yield["NewToken"] = newToken
	vd.Yield["APIEndpoint"] = t.app.BaseURL + "/api"

	t.IndexView.Render(w, r, &vd, statusCode)
}

// newTokenCookieName is the cookie that carries a new token to the page shown
// after it is created.
const newTokenCookieName = "new_api_token"

// newTokenCookiePath is the path of the new token cookie.
const newTokenCookiePath = "/settings/tokens"

func setNewTokenCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     newTokenCookieName,
		Value:    value,
		Path:     newTokenCookiePath,
		MaxAge:   maxAge,
		Secure:   isHTTPS(r),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// newTokenCookieValue returns the cookie value that carries the user's new token.
func newTokenCookieValue(user *database.User, token string) string {
	return strconv.Itoa(user.ID) + ":" + token
}

// popNewToken returns the token that the user just created, if any, and
// clears it so that it is shown only once.
func popNewToken(w http.ResponseWriter, r *http.Request, user *database.User) string {
	c, err := r.Cookie(newTokenCookieName)
	if err != nil {
		return ""
	}

	setNewTokenCookie(w, r, "", -1)
	w.Header().Set("Cache-Control", "no-store")

	token, ok := strings.CutPrefix(c.Value, newTokenCookieValue(user, ""))
	if !ok {
		return ""
	}

	return token
}

// Index renders the user's API tokens.
func (t *Tokens) Index(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", t.IndexView, views.Data{})
		return
	}

	t.render(w, r, views.Data{}, user, popNewToken(w, r, user), http.StatusOK)
}

// Create creates an API token and redirects to the token page, which shows its
// value once.
func (t *Tokens) Create(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", t.IndexView, views.Data{})
		return
	}

	var form createTokenForm
	if err := parseRequestData(r, &form); err != nil {
		handleHTMLError(w, r, err, "parsing payload", t.IndexView, views.Data{})
		return
	}

	_, value, err := t.app.CreateAPIToken(user.ID, form.Name, form.Scopes, form.ExpiresIn, form.Workspace)
	if err != nil {
		vd := views.Data{}
		vd.SetAlert(err, t.IndexView.AlertInBody)
		logError(err, "creating API token")
		t.render(w, r, vd, user, "", getStatusCode(err))
		return
	}

	setNewTokenCookie(w, r, newTokenCookieValue(user, value), 60)
	http.Redirect(w, r, "/settings/tokens", http.StatusSeeOther)
}

// Delete revokes an API token.
func (t *Tokens) Delete(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		handleHTMLError(w, r, app.ErrLoginRequired, "No authenticated user found", t.IndexView, views.Data{})
		return
	}

	tokenID, err := strconv.Atoi(mux.Vars(r)["tokenID"])
	if err != nil {
		handleHTMLError(w, r, app.ErrNotFound, "parsing token id", t.IndexView, views.Data{})
		return
	}

	if err := t.app.DeleteAPIToken(user.ID, tokenID); err != nil {
		if errors.Is(err, app.ErrNotFound) {
			views.RedirectAlert(w, r, "/settings/tokens", http.StatusFound, views.Alert{
				Level:   views.AlertLvlError,
				Message: "Token not found.",
			})
			return
		}

		handleHTMLError(w, r, err, "deleting API token", t.IndexView, views.Data{})
		return
	}

	views.RedirectAlert(w, r, "/settings/tokens", http.StatusFound, views.Alert{
		Level:   views.AlertLvlSuccess,
		Message: "Token revoked.",
	})
}
