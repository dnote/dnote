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
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
)

func setupTokenServer(t *testing.T) (*app.App, func() string) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.Clock = clock.NewMock()
	a.DB = db
	server := MustNewServer(t, &a)
	t.Cleanup(server.Close)

	return &a, func() string { return server.URL }
}

func doWithToken(t *testing.T, endpoint, method, path, body, token string) *http.Response {
	req := testutils.MakeReq(endpoint, method, path, body)
	req.Header.Set("Authorization", "Bearer "+token)

	return testutils.HTTPDo(t, req)
}

func TestCreateTokenPage(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")

		dat := url.Values{}
		dat.Set("name", "laptop")
		dat.Add("scopes", "add:note")
		dat.Add("scopes", "read:note")
		dat.Set("expires_in", "30")
		req := testutils.MakeFormReq(endpoint(), "POST", "/settings/tokens", dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, user)
		authHeader := req.Header.Get("Authorization")

		assert.StatusCodeEquals(t, res, http.StatusSeeOther, "")
		assert.Equal(t, res.Header.Get("Location"), "/settings/tokens", "location mismatch")

		cookie := testutils.GetCookieByName(res.Cookies(), "new_api_token")
		if cookie == nil {
			t.Fatal("new token cookie is not set")
		}
		assert.Equal(t, cookie.Secure, false, "cookie should not be secure over HTTP")

		// The page after the redirect shows the token
		req = testutils.MakeReq(endpoint(), "GET", "/settings/tokens", "")
		req.Header.Set("Authorization", authHeader)
		req.AddCookie(cookie)
		res = testutils.HTTPDo(t, req)
		assert.StatusCodeEquals(t, res, http.StatusOK, "")

		cleared := testutils.GetCookieByName(res.Cookies(), "new_api_token")
		if cleared == nil || cleared.MaxAge >= 0 {
			t.Fatal("new token cookie is not cleared")
		}

		body := getPageBody(t, res)
		value := regexp.MustCompile(`id="T-new-token-value">(dnote_[A-Za-z0-9_-]+)<`).FindStringSubmatch(body)
		if value == nil {
			t.Fatal("new token is not shown")
		}

		var token database.APIToken
		testutils.MustExec(t, a.DB.First(&token), "finding token")
		assert.Equal(t, token.UserID, user.ID, "user mismatch")
		assert.Equal(t, token.Name, "laptop", "name mismatch")
		assert.Equal(t, token.Scopes, "read:note add:note", "scopes mismatch")
		assert.Equal(t, token.Hash, app.HashAPIToken(value[1]), "hash mismatch")
		if token.ExpiresAt == nil || !token.ExpiresAt.After(time.Now().AddDate(0, 0, 29)) {
			t.Fatal("token should expire in 30 days")
		}

		// The value is shown only once
		req = testutils.MakeReq(endpoint(), "GET", "/settings/tokens", "")
		req.Header.Set("Authorization", authHeader)
		res = testutils.HTTPDo(t, req)
		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body = getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, value[1]), false, "token value should not be shown again")
		assert.Equal(t, strings.Contains(body, "laptop"), true, "token should be listed")
		assert.Equal(t, strings.Contains(body, `data-confirm="Revoke laptop?`), true, "revoke should ask to confirm")
	})

	t.Run("another user does not see the token", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		alice := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		bob := testutils.SetupUserData(a.DB, "bob@test.com", "pass1234")

		dat := url.Values{}
		dat.Set("name", "laptop")
		dat.Set("scopes", "read:note")
		req := testutils.MakeFormReq(endpoint(), "POST", "/settings/tokens", dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, alice)
		cookie := testutils.GetCookieByName(res.Cookies(), "new_api_token")
		if cookie == nil {
			t.Fatal("new token cookie is not set")
		}

		req = testutils.MakeReq(endpoint(), "GET", "/settings/tokens", "")
		req.AddCookie(cookie)
		res = testutils.HTTPAuthDo(t, a.DB, req, bob)
		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		assert.Equal(t, strings.Contains(getPageBody(t, res), "T-new-token"), false, "token should not be shown")

		cleared := testutils.GetCookieByName(res.Cookies(), "new_api_token")
		if cleared == nil || cleared.MaxAge >= 0 {
			t.Fatal("new token cookie is not cleared")
		}
	})

	t.Run("logging out clears the token", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")

		req := testutils.MakeFormReq(endpoint(), "POST", "/logout", url.Values{})
		res := testutils.HTTPAuthDo(t, a.DB, req, user)
		assert.StatusCodeEquals(t, res, http.StatusFound, "")

		cleared := testutils.GetCookieByName(res.Cookies(), "new_api_token")
		if cleared == nil || cleared.MaxAge >= 0 {
			t.Fatal("new token cookie is not cleared")
		}
	})

	t.Run("secure cookie over HTTPS", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")

		dat := url.Values{}
		dat.Set("name", "laptop")
		dat.Set("scopes", "read:note")
		req := testutils.MakeFormReq(endpoint(), "POST", "/settings/tokens", dat)
		req.Header.Set("X-Forwarded-Proto", "https")
		res := testutils.HTTPAuthDo(t, a.DB, req, user)
		assert.StatusCodeEquals(t, res, http.StatusSeeOther, "")

		cookie := testutils.GetCookieByName(res.Cookies(), "new_api_token")
		if cookie == nil {
			t.Fatal("new token cookie is not set")
		}
		assert.Equal(t, cookie.Secure, true, "cookie should be secure over HTTPS")

		var token database.APIToken
		testutils.MustExec(t, a.DB.First(&token), "finding token")
		assert.Equal(t, token.ExpiresAt == nil, true, "token should not expire by default")
	})

	t.Run("invalid expiration", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")

		dat := url.Values{}
		dat.Set("name", "laptop")
		dat.Set("scopes", "read:note")
		dat.Set("expires_in", "-1")
		req := testutils.MakeFormReq(endpoint(), "POST", "/settings/tokens", dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, user)

		assert.StatusCodeEquals(t, res, http.StatusBadRequest, "")
		assert.Equal(t, strings.Contains(getPageBody(t, res), "Invalid token expiration."), true, "alert mismatch")
	})

	t.Run("invalid scope", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")

		dat := url.Values{}
		dat.Set("name", "laptop")
		dat.Set("scopes", "admin")
		req := testutils.MakeFormReq(endpoint(), "POST", "/settings/tokens", dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, user)

		assert.StatusCodeEquals(t, res, http.StatusBadRequest, "")
		assert.Equal(t, strings.Contains(getPageBody(t, res), "Invalid token permission."), true, "alert mismatch")

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&count), "counting tokens")
		assert.Equal(t, count, int64(0), "token count mismatch")
	})

	t.Run("guest", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)

		dat := url.Values{}
		dat.Set("name", "laptop")
		dat.Set("scopes", "read:note")
		req := testutils.MakeFormReq(endpoint(), "POST", "/settings/tokens", dat)
		res := testutils.HTTPDo(t, req)

		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "")

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&count), "counting tokens")
		assert.Equal(t, count, int64(0), "token count mismatch")
	})
}

func TestDeleteTokenPage(t *testing.T) {
	t.Run("own token", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		token, value, err := a.CreateAPIToken(user.ID, "laptop", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "creating token")

		dat := url.Values{}
		dat.Set("_method", "DELETE")
		req := testutils.MakeFormReq(endpoint(), "POST", fmt.Sprintf("/settings/tokens/%d", token.ID), dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, user)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")
		assert.Equal(t, res.Header.Get("Location"), "/settings/tokens", "location mismatch")

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&count), "counting tokens")
		assert.Equal(t, count, int64(0), "token should be deleted")

		// The success message is shown once, then cleared for the whole site
		var alertCookies []*http.Cookie
		for _, c := range res.Cookies() {
			if strings.HasPrefix(c.Name, "alert_") {
				alertCookies = append(alertCookies, c)
			}
		}
		req = testutils.MakeReq(endpoint(), "GET", "/settings/tokens", "")
		for _, c := range alertCookies {
			req.AddCookie(c)
		}
		res = testutils.HTTPAuthDo(t, a.DB, req, user)
		assert.Equal(t, strings.Contains(getPageBody(t, res), "Token revoked."), true, "alert should be shown")
		for _, name := range []string{"alert_level", "alert_message"} {
			c := testutils.GetCookieByName(res.Cookies(), name)
			if c == nil || c.MaxAge >= 0 || c.Path != "/" {
				t.Fatalf("%s is not cleared for path /: %+v", name, c)
			}
		}

		res = doWithToken(t, endpoint(), "GET", "/api/v3/notes", "", value)
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "revoked token should not work")
	})

	t.Run("other user's token", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		alice := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		bob := testutils.SetupUserData(a.DB, "bob@test.com", "pass1234")
		token, _, err := a.CreateAPIToken(bob.ID, "bob's", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "creating token")

		dat := url.Values{}
		dat.Set("_method", "DELETE")
		req := testutils.MakeFormReq(endpoint(), "POST", fmt.Sprintf("/settings/tokens/%d", token.ID), dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, alice)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&count), "counting tokens")
		assert.Equal(t, count, int64(1), "other user's token should remain")
	})
}

func TestAPITokenAuth(t *testing.T) {
	t.Run("sets last used time", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		_, value, err := a.CreateAPIToken(user.ID, "reader", []string{database.ScopeReadBook}, 0, "")
		assert.Equal(t, err, nil, "creating token")

		res := doWithToken(t, endpoint(), "GET", "/api/v3/books", "", value)
		assert.StatusCodeEquals(t, res, http.StatusOK, "")

		var token database.APIToken
		testutils.MustExec(t, a.DB.First(&token), "finding token")
		if token.LastUsedAt == nil {
			t.Fatal("last used time is not set")
		}
	})

	t.Run("acts as the token's user", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		_, value, err := a.CreateAPIToken(user.ID, "writer", []string{database.ScopeAddBook}, 0, "")
		assert.Equal(t, err, nil, "creating token")

		res := doWithToken(t, endpoint(), "POST", "/api/v3/books", `{"name": "js"}`, value)
		assert.StatusCodeEquals(t, res, http.StatusCreated, "")

		var book database.Book
		testutils.MustExec(t, a.DB.First(&book), "finding book")
		assert.Equal(t, book.UserID, user.ID, "book user mismatch")
	})

	t.Run("unknown token", func(t *testing.T) {
		_, endpoint := setupTokenServer(t)

		res := doWithToken(t, endpoint(), "GET", "/api/v3/books", "", "dnote_doesnotexist")
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "")
	})

	t.Run("token cannot use the web app", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		_, value, err := a.CreateAPIToken(user.ID, "all", database.APITokenScopes, 0, "")
		assert.Equal(t, err, nil, "creating token")

		res := doWithToken(t, endpoint(), "GET", "/settings/tokens", "", value)
		assert.StatusCodeEquals(t, res, http.StatusFound, "should redirect to login")

		dat := url.Values{}
		dat.Set("name", "another")
		dat.Set("scopes", "read:note")
		req := testutils.MakeFormReq(endpoint(), "POST", "/settings/tokens", dat)
		req.Header.Set("Authorization", "Bearer "+value)
		res = testutils.HTTPDo(t, req)
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "")

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.APIToken{}).Count(&count), "counting tokens")
		assert.Equal(t, count, int64(1), "token should not create tokens")
	})
}

func TestHomeConnect(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	user := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")

	req := testutils.MakeReq(endpoint(), "GET", "/", "")
	res := testutils.HTTPAuthDo(t, a.DB, req, user)
	assert.StatusCodeEquals(t, res, http.StatusOK, "")
	body := getPageBody(t, res)
	assert.Equal(t, strings.Contains(body, "No tokens yet."), true, "summary mismatch")
	assert.Equal(t, strings.Contains(body, `href="/settings/tokens"`), true, "link mismatch")
	assert.Equal(t, strings.Contains(body, `<code id="T-api-endpoint">`+a.BaseURL+`/api</code>`), true, "api endpoint mismatch")
	assert.Equal(t, strings.Contains(body, `<code id="T-mcp-endpoint">`+a.BaseURL+`/api/mcp</code>`), true, "mcp endpoint mismatch")

	_, _, err := a.CreateAPIToken(user.ID, "a", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "creating token")
	_, _, err = a.CreateAPIToken(user.ID, "b", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "creating token")

	req = testutils.MakeReq(endpoint(), "GET", "/", "")
	res = testutils.HTTPAuthDo(t, a.DB, req, user)
	assert.Equal(t, strings.Contains(getPageBody(t, res), "2 tokens."), true, "summary mismatch")
}

func TestSessionCookieSecure(t *testing.T) {
	testCases := []struct {
		name   string
		proto  string
		secure bool
	}{
		{"HTTP", "", false},
		{"HTTPS", "https", true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a, endpoint := setupTokenServer(t)
			testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")

			dat := url.Values{}
			dat.Set("email", "alice@test.com")
			dat.Set("password", "pass1234")
			req := testutils.MakeFormReq(endpoint(), "POST", "/login", dat)
			if tc.proto != "" {
				req.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			res := testutils.HTTPDo(t, req)
			assert.StatusCodeEquals(t, res, http.StatusFound, "")

			cookie := testutils.GetCookieByName(res.Cookies(), "id")
			if cookie == nil {
				t.Fatal("session cookie is not set")
			}
			assert.Equal(t, cookie.Secure, tc.secure, "secure mismatch")
		})
	}
}
