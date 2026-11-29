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
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/testutils"
)

func TestDocs(t *testing.T) {
	t.Run("logged in", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		server := MustNewServer(t, &a)
		defer server.Close()

		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
		req := testutils.MakeReq(server.URL, "GET", "/docs", "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, "T-docs-page"), true, "docs page missing")
		assert.Equal(t, strings.Contains(body, "dnote config set apiEndpoint "+a.BaseURL+"/api"), true, "api endpoint missing")
	})

	t.Run("guest", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := app.NewTest()
		a.DB = db
		server := MustNewServer(t, &a)
		defer server.Close()

		req := testutils.MakeReq(server.URL, "GET", "/docs", "")
		res := testutils.HTTPDo(t, req)

		assert.StatusCodeEquals(t, res, http.StatusOK, "")
		body := getPageBody(t, res)
		assert.Equal(t, strings.Contains(body, "T-docs-page"), true, "docs page missing")
		assert.Equal(t, strings.Contains(body, `href="/login"`), true, "sign in link missing")
		assert.Equal(t, strings.Contains(body, "T-account-menu"), false, "account menu should be hidden")
	})
}
