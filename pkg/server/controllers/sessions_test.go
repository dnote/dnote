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
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
)

const chromeMacUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func TestSessionsPage(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	alice := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
	bob := testutils.SetupUserData(a.DB, "bob@test.com", "pass1234")

	now := time.Now()
	laptop := database.Session{UserID: alice.ID, Key: "laptop", UserAgent: chromeMacUA, IPAddress: "203.0.113.7", LastUsedAt: now, ExpiresAt: now.Add(time.Hour)}
	bobs := database.Session{UserID: bob.ID, Key: "bobs", UserAgent: "Go-http-client/1.1", IPAddress: "198.51.100.9", LastUsedAt: now, ExpiresAt: now.Add(time.Hour)}
	for _, s := range []*database.Session{&laptop, &bobs} {
		testutils.MustExec(t, a.DB.Save(s), "preparing session")
	}

	req := testutils.MakeReq(endpoint(), "GET", "/settings/sessions", "")
	res := testutils.HTTPAuthDo(t, a.DB, req, alice)
	assert.StatusCodeEquals(t, res, http.StatusOK, "")
	body := getPageBody(t, res)

	assert.Equal(t, strings.Contains(body, "Chrome on macOS"), true, "should show the laptop session")
	assert.Equal(t, strings.Contains(body, "203.0.113.7"), true, "should show the laptop IP")
	assert.Equal(t, strings.Contains(body, "This device"), true, "should mark the current session")
	assert.Equal(t, strings.Contains(body, fmt.Sprintf(`action="/settings/sessions/%d"`, laptop.ID)), true, "should let the user sign out the laptop")
	assert.Equal(t, strings.Count(body, `action="/settings/sessions/`), 2, "should let the user sign out every session")
	assert.Equal(t, strings.Contains(body, "198.51.100.9"), false, "should not show other users' sessions")
}

func TestDeleteSessionPage(t *testing.T) {
	t.Run("own session", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		alice := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		session := testutils.SetupSession(a.DB, alice)

		dat := url.Values{}
		dat.Set("_method", "DELETE")
		req := testutils.MakeFormReq(endpoint(), "POST", fmt.Sprintf("/settings/sessions/%d", session.ID), dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, alice)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")
		assert.Equal(t, res.Header.Get("Location"), "/settings/sessions", "location mismatch")

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.Session{}).Where("id = ?", session.ID).Count(&count), "counting sessions")
		assert.Equal(t, count, int64(0), "session should be deleted")

		req = testutils.MakeReq(endpoint(), "GET", "/", "")
		req.Header.Set("Authorization", "Bearer "+session.Key)
		res = testutils.HTTPDo(t, req)
		assert.StatusCodeEquals(t, res, http.StatusFound, "signed out session should be redirected to login")
	})

	t.Run("current session", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		alice := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		session := testutils.SetupSession(a.DB, alice)

		dat := url.Values{}
		dat.Set("_method", "DELETE")
		req := testutils.MakeFormReq(endpoint(), "POST", fmt.Sprintf("/settings/sessions/%d", session.ID), dat)
		req.Header.Set("Authorization", "Bearer "+session.Key)
		res := testutils.HTTPDo(t, req)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")
		assert.Equal(t, res.Header.Get("Location"), "/login", "location mismatch")
		c := testutils.GetCookieByName(res.Cookies(), sessionCookieName)
		if c == nil || c.Value != "" {
			t.Fatalf("session cookie is not cleared: %+v", c)
		}

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.Session{}).Where("id = ?", session.ID).Count(&count), "counting sessions")
		assert.Equal(t, count, int64(0), "session should be deleted")
	})

	t.Run("other user's session", func(t *testing.T) {
		a, endpoint := setupTokenServer(t)
		alice := testutils.SetupUserData(a.DB, "alice@test.com", "pass1234")
		bob := testutils.SetupUserData(a.DB, "bob@test.com", "pass1234")
		session := testutils.SetupSession(a.DB, bob)

		dat := url.Values{}
		dat.Set("_method", "DELETE")
		req := testutils.MakeFormReq(endpoint(), "POST", fmt.Sprintf("/settings/sessions/%d", session.ID), dat)
		res := testutils.HTTPAuthDo(t, a.DB, req, alice)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")

		var count int64
		testutils.MustExec(t, a.DB.Model(&database.Session{}).Where("id = ?", session.ID).Count(&count), "counting sessions")
		assert.Equal(t, count, int64(1), "other user's session should remain")
	})
}

func TestDescribeUserAgent(t *testing.T) {
	testCases := []struct {
		ua       string
		expected string
	}{
		{"", "Unknown device"},
		{"Go-http-client/1.1", "dnote CLI"},
		{chromeMacUA, "Chrome on macOS"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0", "Edge on Windows"},
		{"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", "Firefox on Linux"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1", "Safari on iPhone"},
		{"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36", "Chrome on Android"},
		{"curl/8.7.1", "Unknown device"},
	}

	for _, tc := range testCases {
		t.Run(tc.expected, func(t *testing.T) {
			assert.Equal(t, describeUserAgent(tc.ua), tc.expected, "device mismatch")
		})
	}
}
