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
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
)

// fieldsQueryData has notes with fields for alice, in two books, and a note
// of bob's with the same fields.
type fieldsQueryData struct {
	fieldsTestEnv
	ideas database.Book
	// note uuids by body
	notes map[string]string
}

func setupFieldsQuery(t *testing.T) fieldsQueryData {
	env := setupFieldsTest(t)
	d := fieldsQueryData{fieldsTestEnv: env, notes: map[string]string{}}

	d.ideas = database.Book{UUID: testutils.MustUUID(t), UserID: env.user.ID, Label: "ideas", USN: 1}
	testutils.MustExec(t, env.db.Save(&d.ideas), "preparing book")

	add := func(user database.User, book database.Book, body, f string, deleted bool) {
		n := database.Note{UUID: testutils.MustUUID(t), UserID: user.ID, BookUUID: book.UUID, Body: body, Fields: f, USN: 1, Deleted: deleted}
		testutils.MustExec(t, env.db.Save(&n), "preparing note")
		d.notes[body] = n.UUID
	}
	add(env.user, env.book, "fix the peer loop", `{"status":"ready","tags":["bgp","fsm"]}`, false)
	add(env.user, env.book, "write docs", `{"status":"ready","tags":["docs"]}`, false)
	add(env.user, env.book, "plain note", `{}`, false)
	add(env.user, env.book, "gone", `{"status":"ready"}`, true)
	add(env.user, d.ideas, "an idea about bgp", `{"status":"inbox"}`, false)

	bob := testutils.SetupUserData(env.db, "bob@test.com", "pass1234")
	bobBook := database.Book{UUID: testutils.MustUUID(t), UserID: bob.ID, Label: "tasks", USN: 1}
	testutils.MustExec(t, env.db.Save(&bobBook), "preparing bob's book")
	add(bob, bobBook, "bob's task", `{"status":"ready","tags":["bgp"]}`, false)

	return d
}

// listBodies returns the sorted bodies of the notes in a GET /v3/notes response.
func listBodies(t *testing.T, body string) []string {
	t.Helper()
	var resp struct {
		Notes []struct {
			Body string `json:"content"`
		} `json:"notes"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decoding %s: %v", body, err)
	}

	ret := []string{}
	for _, n := range resp.Notes {
		// search results have highlighted snippets
		ret = append(ret, strings.NewReplacer("<dnotehl>", "", "</dnotehl>", "").Replace(n.Body))
	}
	sort.Strings(ret)
	if resp.Total != len(ret) {
		t.Errorf("total %d, listed %d", resp.Total, len(ret))
	}
	return ret
}

func whereQuery(conds ...string) string {
	v := url.Values{}
	for _, c := range conds {
		v.Add("where", c)
	}
	return v.Encode()
}

func TestListNotes_where(t *testing.T) {
	d := setupFieldsQuery(t)

	cases := []struct {
		query string
		want  []string
	}{
		{whereQuery("status=ready"), []string{"fix the peer loop", "write docs"}},
		{whereQuery("tags=bgp"), []string{"fix the peer loop"}},
		{whereQuery("status=ready", "tags=docs"), []string{"write docs"}},
		{whereQuery("status!=ready"), []string{"an idea about bgp", "plain note"}},
		{whereQuery("tags"), []string{"fix the peer loop", "write docs"}},
		{whereQuery("status=done"), []string{}},
		{whereQuery("status=ready") + "&book=ideas", []string{}},
		{whereQuery("status!=ready") + "&book=ideas", []string{"an idea about bgp"}},
		// q searches the content only, and combines with where
		{"q=bgp", []string{"an idea about bgp"}},
		{"q=bgp&" + whereQuery("status=inbox"), []string{"an idea about bgp"}},
		{"q=peer&" + whereQuery("status=inbox"), []string{}},
		{"", []string{"an idea about bgp", "fix the peer loop", "plain note", "write docs"}},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			status, body := d.do(t, "GET", "/v3/notes?"+tc.query, "")
			assert.Equal(t, status, http.StatusOK, body)
			assert.DeepEqual(t, listBodies(t, body), tc.want, "notes")
		})
	}

	for _, bad := range []string{"Status=ready", "=x", "a b"} {
		status, body := d.do(t, "GET", "/v3/notes?"+whereQuery(bad), "")
		assert.Equal(t, status, http.StatusBadRequest, fmt.Sprintf("where %q: %s", bad, body))
	}
}

func TestListFields(t *testing.T) {
	d := setupFieldsQuery(t)

	get := func(query string) map[string]map[string]int {
		t.Helper()
		status, body := d.do(t, "GET", "/v3/fields?"+query, "")
		assert.Equal(t, status, http.StatusOK, body)

		var resp struct {
			Fields map[string]map[string]int `json:"fields"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("decoding %s: %v", body, err)
		}
		return resp.Fields
	}

	// bob's note and the deleted note are not counted
	assert.DeepEqual(t, get(""), map[string]map[string]int{
		"status": {"ready": 2, "inbox": 1},
		"tags":   {"bgp": 1, "fsm": 1, "docs": 1},
	}, "all books")

	assert.DeepEqual(t, get("book=ideas"), map[string]map[string]int{
		"status": {"inbox": 1},
	}, "one book")

	assert.DeepEqual(t, get("book=tasks&"+whereQuery("tags=docs")), map[string]map[string]int{
		"status": {"ready": 1},
		"tags":   {"docs": 1},
	}, "a book and a condition")

	assert.DeepEqual(t, get(whereQuery("status=done")), map[string]map[string]int{}, "nothing matches")

	status, body := d.do(t, "GET", "/v3/fields?"+whereQuery("Bad"), "")
	assert.Equal(t, status, http.StatusBadRequest, body)
}

func TestMCP_fields(t *testing.T) {
	a, endpoint := setupTokenServer(t)
	f := setupTokenData(t, a.DB, "alice@test.com")
	_, token, err := a.CreateAPIToken(f.user.ID, "claude",
		[]string{database.ScopeReadNote, database.ScopeAddNote, database.ScopeEditNote}, 0)
	assert.Equal(t, err, nil, "creating token")

	call := func(name, args string) map[string]any {
		t.Helper()
		var ret map[string]any
		mcpCallJSON(t, endpoint(), token, name, args, &ret)
		return ret
	}

	created := call("create_note", fmt.Sprintf(`{"book_uuid": %q, "content": "task", "fields": {"status": "inbox", "tags": ["bgp"]}}`, f.bookUUID))
	created = created["result"].(map[string]any)
	uuid := created["uuid"].(string)
	assert.DeepEqual(t, created["fields"], map[string]any{"status": "inbox", "tags": []any{"bgp"}}, "created fields")

	updated := call("update_note", fmt.Sprintf(`{"uuid": %q, "fields": {"status": "ready", "owner": null}, "add": {"tags": ["rib"]}, "remove": {"tags": ["bgp"]}}`, uuid))
	updated = updated["result"].(map[string]any)
	assert.DeepEqual(t, updated["fields"], map[string]any{"status": "ready", "tags": []any{"rib"}}, "updated fields")
	assert.Equal(t, updated["content"], "task", "content should not change")

	listed := call("list_notes", `{"where": ["status=ready", "tags=rib"]}`)
	notes := listed["notes"].([]any)
	assert.Equal(t, len(notes), 1, "list_notes where")
	assert.Equal(t, notes[0].(map[string]any)["uuid"], uuid, "listed note")

	fieldValues := call("list_fields", `{}`)
	assert.DeepEqual(t, fieldValues["fields"], map[string]any{
		"status": map[string]any{"ready": float64(1)},
		"tags":   map[string]any{"rib": float64(1)},
	}, "list_fields")

	text, isErr := mcpCallTool(t, endpoint(), token, "list_notes", `{"where": ["Bad"]}`)
	assert.Equal(t, isErr, true, "invalid where should fail: "+text)
	assert.Equal(t, strings.Contains(text, "invalid"), true, "error should say why: "+text)

	text, isErr = mcpCallTool(t, endpoint(), token, "update_note", fmt.Sprintf(`{"uuid": %q, "fields": {"status": 1}}`, uuid))
	assert.Equal(t, isErr, true, "a number is not a field value: "+text)
}
