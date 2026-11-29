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
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"github.com/pkg/errors"
)

func getPageBody(t *testing.T, res *http.Response) string {
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(errors.Wrap(err, "reading body"))
	}

	return string(body)
}

func TestHome(t *testing.T) {
	t.Run("with notes", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		a.Clock = clock.NewMock()
		server := MustNewServer(t, &a)
		defer server.Close()

		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
		b := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "golang"}
		testutils.MustExec(t, db.Save(&b), "preparing book")
		n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: b.UUID, Body: "use gofmt"}
		testutils.MustExec(t, db.Save(&n), "preparing note")

		req := testutils.MakeReq(server.URL, "GET", "/", "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, `id="T-note-count" class="stat-value">1<`), true, "note count missing")
		assert.Equal(t, strings.Contains(body, `id="T-book-count" class="stat-value">1<`), true, "book count missing")
		assert.Equal(t, strings.Contains(body, "use gofmt"), true, "recent note missing")
		assert.Equal(t, strings.Contains(body, "golang"), true, "book missing")
		assert.Equal(t, strings.Contains(body, "T-home-empty"), false, "empty state should be hidden")
	})

	t.Run("empty", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		a.Clock = clock.NewMock()
		server := MustNewServer(t, &a)
		defer server.Close()

		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

		req := testutils.MakeReq(server.URL, "GET", "/", "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, "T-home-empty"), true, "empty state missing")
		assert.Equal(t, strings.Contains(body, "dnote config set apiEndpoint "+a.BaseURL+"/api"), true, "api endpoint missing")
		assert.Equal(t, strings.Contains(body, "dnote login -u alice@test.com"), true, "login command missing")
	})

	t.Run("guest", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		server := MustNewServer(t, &a)
		defer server.Close()

		req := testutils.MakeReq(server.URL, "GET", "/", "")
		res := testutils.HTTPDo(t, req)

		assert.StatusCodeEquals(t, res, http.StatusFound, "")
		assert.Equal(t, strings.HasPrefix(res.Header.Get("Location"), "/login"), true, "should redirect to login")
	})
}

func TestSettingsPage(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

	req := testutils.MakeReq(server.URL, "GET", "/settings", "")
	res := testutils.HTTPAuthDo(t, db, req, user)

	assert.StatusCodeEquals(t, res, http.StatusOK, "")
	assert.Equal(t, strings.Contains(getPageBody(t, res), "T-settings-page"), true, "settings page missing")
}

func TestNotePreview(t *testing.T) {
	testCases := []struct {
		body     string
		max      int
		expected string
	}{
		{body: "hello", max: 10, expected: "hello"},
		{body: "# title\n\n  some   text\n", max: 50, expected: "# title some text"},
		{body: "hello world", max: 5, expected: "hello…"},
		{body: "안녕하세요 세계", max: 3, expected: "안녕하…"},
		{body: "", max: 5, expected: ""},
	}

	for idx, tc := range testCases {
		assert.Equal(t, notePreview(tc.body, tc.max), tc.expected, fmt.Sprintf("result mismatch for case %d", idx))
	}
}

func TestFormatCount(t *testing.T) {
	testCases := []struct {
		n        int64
		expected string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{1234567, "1,234,567"},
		{-1234, "-1,234"},
	}

	for _, tc := range testCases {
		assert.Equal(t, formatCount(tc.n), tc.expected, fmt.Sprintf("result mismatch for %d", tc.n))
	}
}
