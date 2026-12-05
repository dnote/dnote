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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/consts"
	"github.com/dnote/dnote/pkg/server/context"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/log"
	"github.com/dnote/dnote/pkg/server/views"
	"github.com/gorilla/schema"
)

func parseRequestData(r *http.Request, dst any) error {
	ct := r.Header.Get("Content-Type")

	if ct == consts.ContentTypeForm {
		if err := parseForm(r, dst); err != nil {
			return fmt.Errorf("parsing form: %w", err)
		}

		return nil
	}

	// default to JSON
	if err := parseJSON(r, dst); err != nil {
		return fmt.Errorf("parsing JSON: %w", err)
	}

	return nil
}

func parseForm(r *http.Request, dst any) error {
	if err := r.ParseForm(); err != nil {
		return err
	}

	return parseValues(r.PostForm, dst)
}

func parseValues(values url.Values, dst any) error {
	dec := schema.NewDecoder()

	// Ignore CSRF token field
	dec.IgnoreUnknownKeys(true)

	if err := dec.Decode(dst, values); err != nil {
		return err
	}

	return nil
}

func parseJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)

	if err := dec.Decode(dst); err != nil {
		return err
	}

	return nil
}

// GetCredential extracts a session key from the request from the request header. Concretely,
// it first looks at the 'Cookie' and then the 'Authorization' header. If no credential is found,
// it returns an empty string.
func GetCredential(r *http.Request) (string, error) {
	ret, err := getSessionKeyFromCookie(r)
	if err != nil {
		return "", fmt.Errorf("getting session key from cookie: %w", err)
	}
	if ret != "" {
		return ret, nil
	}

	ret, err = getSessionKeyFromAuth(r)
	if err != nil {
		return "", fmt.Errorf("getting session key from Authorization header: %w", err)
	}

	return ret, nil
}

// getSessionKeyFromCookie reads and returns a session key from the cookie sent by the
// request. If no session key is found, it returns an empty string
func getSessionKeyFromCookie(r *http.Request) (string, error) {
	c, err := r.Cookie("id")

	if err == http.ErrNoCookie {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("reading cookie: %w", err)
	}

	return c.Value, nil
}

// getSessionKeyFromAuth reads and returns a session key from the Authorization header
func getSessionKeyFromAuth(r *http.Request) (string, error) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", nil
	}

	payload, err := parseAuthHeader(h)
	if err != nil {
		return "", fmt.Errorf("parsing the authorization header: %w", err)
	}
	if payload.scheme != "Bearer" {
		return "", errors.New("unsupported scheme")
	}

	return payload.credential, nil
}

func parseAuthHeader(h string) (authHeader, error) {
	parts := strings.Split(h, " ")

	if len(parts) != 2 {
		return authHeader{}, errors.New("Invalid authorization header")
	}

	parsed := authHeader{
		scheme:     parts[0],
		credential: parts[1],
	}

	return parsed, nil
}

type authHeader struct {
	scheme     string
	credential string
}

const (
	sessionCookieName = "id"
	sessionCookiePath = "/"
)

// isHTTPS reports whether the request came over HTTPS, directly or through a proxy.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, key string, expires time.Time) {
	cookie := http.Cookie{
		Name:     sessionCookieName,
		Value:    key,
		Expires:  expires,
		Path:     sessionCookiePath,
		Secure:   isHTTPS(r),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	http.SetCookie(w, &cookie)
}

func unsetSessionCookie(w http.ResponseWriter) {
	expires := time.Now().Add(time.Hour * -24 * 30)
	cookie := http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Expires:  expires,
		Path:     sessionCookiePath,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}

	w.Header().Set("Cache-Control", "no-cache")
	http.SetCookie(w, &cookie)
}

// SessionResponse is a response containing a session information
type SessionResponse struct {
	Key       string `json:"key"`
	ExpiresAt int64  `json:"expires_at"`
}

func logError(err error, msg string) {
	log.ErrorWrap(err, msg)
}

// errorStatusCodes maps errors to the HTTP status codes of their responses.
var errorStatusCodes = map[error]int{
	app.ErrNotFound:                     http.StatusNotFound,
	app.ErrLoginInvalid:                 http.StatusUnauthorized,
	app.ErrDuplicateEmail:               http.StatusBadRequest,
	app.ErrEmailRequired:                http.StatusBadRequest,
	app.ErrPasswordTooShort:             http.StatusBadRequest,
	app.ErrLoginRequired:                http.StatusUnauthorized,
	app.ErrBookUUIDRequired:             http.StatusBadRequest,
	app.ErrEmptyUpdate:                  http.StatusBadRequest,
	app.ErrInvalidUUID:                  http.StatusBadRequest,
	app.ErrDuplicateBook:                http.StatusConflict,
	app.ErrInvalidToken:                 http.StatusBadRequest,
	app.ErrPasswordResetTokenExpired:    http.StatusGone,
	app.ErrPasswordConfirmationMismatch: http.StatusBadRequest,
	app.ErrInvalidPasswordChangeInput:   http.StatusBadRequest,
	app.ErrInvalidPassword:              http.StatusUnauthorized,
	app.ErrAPITokenNameRequired:         http.StatusBadRequest,
	app.ErrAPITokenNameTooLong:          http.StatusBadRequest,
	app.ErrAPITokenScopeRequired:        http.StatusBadRequest,
	app.ErrInvalidAPITokenScope:         http.StatusBadRequest,
	app.ErrInvalidAPITokenExpiry:        http.StatusBadRequest,
	app.ErrInvalidAPITokenName:          http.StatusBadRequest,
	app.ErrAPITokenLimitReached:         http.StatusBadRequest,
	app.ErrEmailTooLong:                 http.StatusBadRequest,
	app.ErrMissingToken:                 http.StatusBadRequest,
	app.ErrExpiredToken:                 http.StatusGone,
	app.ErrPasswordResetUnavailable:     http.StatusNotFound,
	app.ErrInvalidWorkspaceName:         http.StatusBadRequest,
	app.ErrDuplicateWorkspace:           http.StatusConflict,
	app.ErrWorkspaceNotFound:            http.StatusNotFound,
	app.ErrRemoveDefaultWorkspace:       http.StatusBadRequest,
	app.ErrWorkspaceNotEmpty:            http.StatusConflict,
	app.ErrWorkspaceToken:               http.StatusForbidden,
}

func getStatusCode(err error) int {
	if _, ok := errors.AsType[app.BookNameError](err); ok {
		return http.StatusBadRequest
	}

	for target, code := range errorStatusCodes {
		if errors.Is(err, target) {
			return code
		}
	}

	return http.StatusInternalServerError
}

// handleHTMLError writes the error to the log and sets the error message in the data.
func handleHTMLError(w http.ResponseWriter, r *http.Request, err error, msg string, v *views.View, d views.Data) {
	statusCode := getStatusCode(err)

	logError(err, msg)

	d.SetAlert(err, v.AlertInBody)
	v.Render(w, r, &d, statusCode)
}

// handleJSONError logs the error and responds with the given status code with a generic status text
func handleJSONError(w http.ResponseWriter, err error, msg string) {
	logError(err, msg)
	http.Error(w, errorText(err), getStatusCode(err))
}

// respondAPI runs an API operation for the signed in user, in the workspace
// that the workspace query parameter names, and writes its result.
func respondAPI[P, R any](w http.ResponseWriter, r *http.Request, a *app.App, statusCode int, p P, op func(*app.App, database.User, database.Workspace, P) (R, error)) {
	user := context.User(r.Context())
	if user == nil {
		handleJSONError(w, app.ErrLoginRequired, "authenticating")
		return
	}

	ws, err := a.ResolveWorkspace(*user, context.APIToken(r.Context()), r.URL.Query().Get("workspace"))
	if err != nil {
		handleJSONError(w, err, "finding the workspace")
		return
	}

	res, err := op(a, *user, ws, p)
	if err != nil {
		handleJSONError(w, err, r.Method+" "+r.URL.Path)
		return
	}

	respondJSON(w, statusCode, res)
}

// respondUserAPI runs an API operation that doesn't act in a workspace for
// the signed in user, and writes its result. token is the API token of the
// request, or nil.
func respondUserAPI[P, R any](w http.ResponseWriter, r *http.Request, a *app.App, statusCode int, p P, op func(*app.App, database.User, *database.APIToken, P) (R, error)) {
	user := context.User(r.Context())
	if user == nil {
		handleJSONError(w, app.ErrLoginRequired, "authenticating")
		return
	}

	res, err := op(a, *user, context.APIToken(r.Context()), p)
	if err != nil {
		handleJSONError(w, err, r.Method+" "+r.URL.Path)
		return
	}

	respondJSON(w, statusCode, res)
}

// errorText returns the message to show for an API error.
func errorText(err error) string {
	if pErr, ok := errors.AsType[views.PublicError](err); ok {
		return pErr.Public()
	}

	return http.StatusText(getStatusCode(err))
}

// respondWithSession makes a HTTP response with the session from the user with the given userID.
// It sets the HTTP-Only cookie for browser clients and also sends a JSON response for non-browser clients.
func respondWithSession(w http.ResponseWriter, r *http.Request, statusCode int, session *database.Session) {
	setSessionCookie(w, r, session.Key, session.ExpiresAt)

	response := SessionResponse{
		Key:       session.Key,
		ExpiresAt: session.ExpiresAt.Unix(),
	}

	w.Header().Set("Content-Type", "application/json")

	dat, err := json.Marshal(response)
	if err != nil {
		handleJSONError(w, err, "encoding response")
		return
	}

	w.WriteHeader(statusCode)
	w.Write(dat)
}

// respondJSON encodes the given payload into a JSON format and writes it to the given response writer
func respondJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json")

	dat, err := json.Marshal(payload)
	if err != nil {
		handleJSONError(w, err, "encoding response")
		return
	}

	w.WriteHeader(statusCode)
	w.Write(dat)
}

func getClientType(r *http.Request) string {
	origin := r.Header.Get("Origin")

	if strings.HasPrefix(origin, "moz-extension://") {
		return "firefox-extension"
	}

	if strings.HasPrefix(origin, "chrome-extension://") {
		return "chrome-extension"
	}

	userAgent := r.Header.Get("User-Agent")
	if strings.HasPrefix(userAgent, "Go-http-client") {
		return "cli"
	}

	return "web"
}
