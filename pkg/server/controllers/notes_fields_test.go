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
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"github.com/dnote/dnote/pkg/types"
	"gorm.io/gorm"
)

type fieldsTestEnv struct {
	db     *gorm.DB
	server *httptest.Server
	user   database.User
	book   database.Book
}

func setupFieldsTest(t *testing.T) fieldsTestEnv {
	db := testutils.InitMemoryDB(t)

	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	t.Cleanup(server.Close)

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	book := database.Book{UUID: testutils.MustUUID(t), UserID: user.ID, Label: "tasks", USN: 1}
	testutils.MustExec(t, db.Save(&book), "preparing book")
	testutils.MustExec(t, db.Model(&user).Update("max_usn", 1), "preparing user max_usn")

	return fieldsTestEnv{db: db, server: server, user: user, book: book}
}

func (env fieldsTestEnv) do(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req := testutils.MakeReq(env.server.URL, method, "/api"+path, body)
	res := testutils.HTTPAuthDo(t, env.db, req, env.user)
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func (env fieldsTestEnv) note(t *testing.T, uuid string) database.Note {
	t.Helper()
	var n database.Note
	testutils.MustExec(t, env.db.Where("uuid = ?", uuid).First(&n), "finding note")
	return n
}

// fieldValues returns the server's note_field_values rows of a note as "key=value".
func (env fieldsTestEnv) fieldValues(t *testing.T, uuid string) []string {
	t.Helper()
	var rows []struct{ Key, Value string }
	testutils.MustExec(t, env.db.Raw(`SELECT v.key, v.value FROM note_field_values v
		INNER JOIN notes ON notes.id = v.note_id WHERE notes.uuid = ?`, uuid).Scan(&rows), "querying note_field_values")

	ret := []string{}
	for _, r := range rows {
		ret = append(ret, r.Key+"="+r.Value)
	}
	sort.Strings(ret)
	return ret
}

// resultFields returns the fields of the note in a create or update response.
func resultFields(t *testing.T, body string) string {
	t.Helper()
	var resp struct {
		Result struct {
			UUID   string          `json:"uuid"`
			Fields json.RawMessage `json:"fields"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decoding %s: %v", body, err)
	}
	return string(resp.Result.Fields)
}

func (env fieldsTestEnv) createNote(t *testing.T, fieldsJSON string) string {
	t.Helper()
	status, body := env.do(t, "POST", "/v3/notes", fmt.Sprintf(`{"book_uuid": "%s", "content": "note body", "fields": %s}`, env.book.UUID, fieldsJSON))
	assert.Equal(t, status, http.StatusCreated, body)

	var resp CreateNoteResp
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Result.UUID
}

func TestCreateNote_fields(t *testing.T) {
	env := setupFieldsTest(t)

	status, body := env.do(t, "POST", "/v3/notes", fmt.Sprintf(`{"book_uuid": "%s", "content": "c", "fields": {"tags": ["b", "a"], "status": "inbox"}}`, env.book.UUID))
	assert.Equal(t, status, http.StatusCreated, body)
	assert.Equal(t, resultFields(t, body), `{"status":"inbox","tags":["b","a"]}`, "response fields")

	var resp CreateNoteResp
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	n := env.note(t, resp.Result.UUID)
	assert.Equal(t, n.Fields, `{"status":"inbox","tags":["b","a"]}`, "stored fields")
	assert.DeepEqual(t, env.fieldValues(t, n.UUID), []string{"status=inbox", "tags=a", "tags=b"}, "note_field_values")

	// without fields, as old clients do
	status, body = env.do(t, "POST", "/v3/notes", fmt.Sprintf(`{"book_uuid": "%s", "content": "c2"}`, env.book.UUID))
	assert.Equal(t, status, http.StatusCreated, body)
	assert.Equal(t, resultFields(t, body), `{}`, "response fields without fields")
}

func TestCreateNote_invalidFields(t *testing.T) {
	testCases := []string{
		`{"Status": "x"}`,
		`{"status": 1}`,
		`{"tags": []}`,
		`{"a": {"b": "c"}}`,
		`{"a": "` + strings.Repeat("x", 1025) + `"}`,
	}

	for _, tc := range testCases {
		t.Run(tc, func(t *testing.T) {
			env := setupFieldsTest(t)

			status, body := env.do(t, "POST", "/v3/notes", fmt.Sprintf(`{"book_uuid": "%s", "content": "c", "fields": %s}`, env.book.UUID, tc))
			assert.Equal(t, status, http.StatusBadRequest, body)

			var count int64
			testutils.MustExec(t, env.db.Model(&database.Note{}).Count(&count), "counting notes")
			assert.Equal(t, count, int64(0), "no note should be created")
		})
	}
}

func TestUpdateNote_fields(t *testing.T) {
	testCases := []struct {
		name       string
		payload    string
		wantFields string
		wantBody   string
	}{
		{
			name:       "set, unset and add",
			payload:    `{"fields": {"status": "done", "owner": null}, "add": {"tags": ["b"]}}`,
			wantFields: `{"status":"done","tags":["a","b"]}`,
			wantBody:   "note body",
		},
		{
			name:       "remove the last item removes the key",
			payload:    `{"remove": {"tags": ["a"]}}`,
			wantFields: `{"owner":"x","status":"inbox"}`,
			wantBody:   "note body",
		},
		{
			name:       "content only, as old clients send, keeps the fields",
			payload:    `{"content": "new body", "book_uuid": null}`,
			wantFields: `{"owner":"x","status":"inbox","tags":["a"]}`,
			wantBody:   "new body",
		},
		{
			name:       "fields only keep the body",
			payload:    `{"fields": {"status": "ready"}}`,
			wantFields: `{"owner":"x","status":"ready","tags":["a"]}`,
			wantBody:   "note body",
		},
		{
			name:       "content and fields",
			payload:    `{"content": "new body", "fields": {"status": "ready"}}`,
			wantFields: `{"owner":"x","status":"ready","tags":["a"]}`,
			wantBody:   "new body",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := setupFieldsTest(t)
			uuid := env.createNote(t, `{"status": "inbox", "owner": "x", "tags": ["a"]}`)
			before := env.note(t, uuid)

			status, body := env.do(t, "PATCH", "/v3/notes/"+uuid, tc.payload)
			assert.Equal(t, status, http.StatusOK, body)
			assert.Equal(t, resultFields(t, body), tc.wantFields, "response fields")

			n := env.note(t, uuid)
			assert.Equal(t, n.Fields, tc.wantFields, "stored fields")
			assert.Equal(t, n.Body, tc.wantBody, "body")
			assert.Equal(t, n.BookUUID, env.book.UUID, "book")
			assert.Equal(t, n.USN, before.USN+1, "a field change is an edit with a new usn")
		})
	}
}

func TestUpdateNote_invalidFields(t *testing.T) {
	for _, payload := range []string{
		`{"fields": {"Bad": "x"}}`,
		`{"add": {"bad key": ["x"]}}`,
		`{"fields": {"a": "` + strings.Repeat("x", 1025) + `"}}`,
	} {
		t.Run(payload, func(t *testing.T) {
			env := setupFieldsTest(t)
			uuid := env.createNote(t, `{"status": "inbox"}`)
			before := env.note(t, uuid)

			status, body := env.do(t, "PATCH", "/v3/notes/"+uuid, payload)
			assert.Equal(t, status, http.StatusBadRequest, body)

			n := env.note(t, uuid)
			assert.Equal(t, n.Fields, `{"status":"inbox"}`, "fields unchanged")
			assert.Equal(t, n.USN, before.USN, "usn unchanged")
		})
	}
}

func TestUpdateNote_emptyPatch(t *testing.T) {
	env := setupFieldsTest(t)
	uuid := env.createNote(t, `{"status": "inbox"}`)

	status, body := env.do(t, "PATCH", "/v3/notes/"+uuid, `{"fields": {}, "add": {}}`)
	assert.Equal(t, status, http.StatusBadRequest, body)
}

func TestDeleteNote_fields(t *testing.T) {
	env := setupFieldsTest(t)
	uuid := env.createNote(t, `{"status": "inbox"}`)

	status, body := env.do(t, "DELETE", "/v3/notes/"+uuid, "")
	assert.Equal(t, status, http.StatusOK, body)

	n := env.note(t, uuid)
	assert.Equal(t, n.Fields, "{}", "a deleted note keeps no fields, like no body")
	assert.DeepEqual(t, env.fieldValues(t, uuid), []string{}, "note_field_values")
}

func TestGetNotes_fields(t *testing.T) {
	env := setupFieldsTest(t)
	uuid := env.createNote(t, `{"status": "inbox"}`)

	for _, path := range []string{"/v3/notes", "/v3/notes?q=body", "/v3/notes/" + uuid} {
		t.Run(path, func(t *testing.T) {
			status, body := env.do(t, "GET", path, "")
			assert.Equal(t, status, http.StatusOK, body)
			assert.Equal(t, strings.Contains(body, `"fields":{"status":"inbox"}`), true, "fields in "+body)
		})
	}
}

func TestSync_fields(t *testing.T) {
	env := setupFieldsTest(t)
	uuid := env.createNote(t, `{"status": "inbox", "tags": ["a"]}`)
	plain := env.createNote(t, `{}`)

	status, body := env.do(t, "GET", "/v3/sync/state", "")
	assert.Equal(t, status, http.StatusOK, body)
	var state types.GetSyncStateResp
	if err := json.Unmarshal([]byte(body), &state); err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, state.HasFeature(types.FeatureFields), true, "sync state should announce fields")

	status, body = env.do(t, "GET", "/v3/sync/fragment?after_usn=0", "")
	assert.Equal(t, status, http.StatusOK, body)
	var frag types.GetSyncFragmentResp
	if err := json.Unmarshal([]byte(body), &frag); err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, n := range frag.Fragment.Notes {
		if n.Fields == nil {
			t.Fatalf("note %s has no fields in the fragment: none must be sent as {}, never left out", n.UUID)
		}
		got[n.UUID] = n.Fields.String()
	}
	assert.Equal(t, got[uuid], `{"status":"inbox","tags":["a"]}`, "fields of the note")
	assert.Equal(t, got[plain], `{}`, "fields of the note without fields")
}
