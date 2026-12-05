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

package sync

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/dnote/dnote/pkg/fields"
	"github.com/dnote/dnote/pkg/types"
)

func mustFields(t *testing.T, s string) *fields.Fields {
	t.Helper()
	f, err := fields.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return &f
}

type localFieldsState struct {
	body   string
	dirty  bool
	fields string
	synced string
}

func getLocalFieldsState(t *testing.T, db *database.DB, uuid string) localFieldsState {
	t.Helper()
	var s localFieldsState
	database.MustScan(t, "scanning note", db.QueryRow("SELECT body, dirty, fields, synced_fields FROM notes WHERE uuid = ?", uuid),
		&s.body, &s.dirty, &s.fields, &s.synced)
	return s
}

func TestMergeNote_fields(t *testing.T) {
	testCases := []struct {
		name         string
		localDirty   bool
		localDeleted bool
		localFields  string
		localSynced  string
		serverFields *fields.Fields
		want         localFieldsState
	}{
		{
			name:         "unchanged locally: take the server's",
			localFields:  `{"status":"inbox"}`,
			localSynced:  `{"status":"inbox"}`,
			serverFields: mustFields(t, `{"status":"ready","tags":["a"]}`),
			want:         localFieldsState{body: "server body", fields: `{"status":"ready","tags":["a"]}`, synced: `{"status":"ready","tags":["a"]}`},
		},
		{
			name:         "server without fields: keep the local fields and base",
			localFields:  `{"status":"doing"}`,
			localSynced:  `{"status":"inbox"}`,
			serverFields: nil,
			want:         localFieldsState{body: "server body", fields: `{"status":"doing"}`, synced: `{"status":"inbox"}`},
		},
		{
			name:         "field change not yet sent, note not dirty: keep it, take the server's other changes",
			localFields:  `{"priority":"p1","status":"inbox"}`,
			localSynced:  `{"status":"inbox"}`,
			serverFields: mustFields(t, `{"status":"ready"}`),
			want:         localFieldsState{body: "server body", fields: `{"priority":"p1","status":"ready"}`, synced: `{"status":"ready"}`},
		},
		{
			name:         "dirty note: fields merge alongside the body",
			localDirty:   true,
			localFields:  `{"tags":["a","b"]}`,
			localSynced:  `{"tags":["a"]}`,
			serverFields: mustFields(t, `{"tags":["a","c"]}`),
			want: localFieldsState{
				body:   "<<<<<<< Local\nlocal body\n=======\nserver body\n>>>>>>> Server\n",
				dirty:  true,
				fields: `{"tags":["a","c","b"]}`,
				synced: `{"tags":["a","c"]}`,
			},
		},
		{
			name:         "same key changed on both sides: server wins, local value reported in the body",
			localFields:  `{"status":"doing"}`,
			localSynced:  `{"status":"inbox"}`,
			serverFields: mustFields(t, `{"status":"done"}`),
			want: localFieldsState{
				body:   "<<<<<<< Local\nstatus: doing\n=======\nstatus: done\n>>>>>>> Server\n\nserver body",
				dirty:  true,
				fields: `{"status":"done"}`,
				synced: `{"status":"done"}`,
			},
		},
		{
			name:         "deleted locally: take the server's copy",
			localDeleted: true,
			localDirty:   true,
			localFields:  `{"status":"doing"}`,
			localSynced:  `{"status":"inbox"}`,
			serverFields: mustFields(t, `{"status":"done"}`),
			want:         localFieldsState{body: "server body", fields: `{"status":"done"}`, synced: `{"status":"done"}`},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			db := database.InitTestMemoryDB(t)
			database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label, usn) VALUES (?, ?, ?)", "b1-uuid", "b1", 1)
			database.MustExec(t, "inserting note", db,
				"INSERT INTO notes (uuid, book_uuid, body, added_on, usn, dirty, deleted, fields, synced_fields) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
				"n1-uuid", "b1-uuid", "local body", 1, 2, tc.localDirty, tc.localDeleted, tc.localFields, tc.localSynced)

			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			localNote, err := getLocalNote(tx, "n1-uuid")
			if err != nil {
				t.Fatal(err)
			}
			err = mergeNote(tx, types.SyncFragNote{
				UUID:     "n1-uuid",
				BookUUID: "b1-uuid",
				USN:      5,
				Body:     "server body",
				Fields:   tc.serverFields,
			}, localNote)
			if err != nil {
				tx.Rollback()
				t.Fatal(err)
			}
			tx.Commit()

			got := getLocalFieldsState(t, db, "n1-uuid")
			assert.Equal(t, got.body, tc.want.body, "body mismatch")
			assert.Equal(t, got.dirty, tc.want.dirty, "dirty mismatch")
			assert.Equal(t, got.fields, tc.want.fields, "fields mismatch")
			assert.Equal(t, got.synced, tc.want.synced, "synced_fields mismatch")
		})
	}
}

func TestStepSyncNote_newNoteFields(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label, usn) VALUES (?, ?, ?)", "b1-uuid", "b1", 1)

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := stepSyncNote(tx, types.SyncFragNote{UUID: "n1-uuid", BookUUID: "b1-uuid", USN: 3, Body: "n1", Fields: mustFields(t, `{"status":"ready"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := stepSyncNote(tx, types.SyncFragNote{UUID: "n2-uuid", BookUUID: "b1-uuid", USN: 4, Body: "n2"}); err != nil {
		t.Fatal(err)
	}
	tx.Commit()

	n1 := getLocalFieldsState(t, db, "n1-uuid")
	assert.Equal(t, n1.fields, `{"status":"ready"}`, "n1 fields")
	assert.Equal(t, n1.synced, `{"status":"ready"}`, "n1 synced_fields")

	n2 := getLocalFieldsState(t, db, "n2-uuid")
	assert.Equal(t, n2.fields, `{}`, "n2 fields")
	assert.Equal(t, n2.synced, `{}`, "n2 synced_fields")
}

func TestSyncDeleteNote_unsentFields(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label, usn) VALUES (?, ?, ?)", "b1-uuid", "b1", 1)
	database.MustExec(t, "inserting n1 with unsent fields", db,
		"INSERT INTO notes (uuid, book_uuid, body, added_on, usn, dirty, fields, synced_fields) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		"n1-uuid", "b1-uuid", "n1", 1, 2, false, `{"a":"1"}`, `{}`)
	database.MustExec(t, "inserting n2 synced", db,
		"INSERT INTO notes (uuid, book_uuid, body, added_on, usn, dirty, fields, synced_fields) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		"n2-uuid", "b1-uuid", "n2", 1, 3, false, `{"a":"1"}`, `{"a":"1"}`)

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := syncDeleteNote(tx, "n1-uuid"); err != nil {
		t.Fatal(err)
	}
	if err := syncDeleteNote(tx, "n2-uuid"); err != nil {
		t.Fatal(err)
	}
	tx.Commit()

	var count int
	database.MustScan(t, "counting n1", db.QueryRow("SELECT count(*) FROM notes WHERE uuid = ?", "n1-uuid"), &count)
	assert.Equal(t, count, 1, "a note with unsent field changes should be kept, like a dirty note")
	database.MustScan(t, "counting n2", db.QueryRow("SELECT count(*) FROM notes WHERE uuid = ?", "n2-uuid"), &count)
	assert.Equal(t, count, 0, "a synced note should be deleted")
}

// sentRequest is a request that sendNotes made to the test server.
type sentRequest struct {
	method string
	path   string
	body   map[string]json.RawMessage
}

// setupSendNotesFields inserts notes covering the cases of sending fields and
// returns a test server that records the requests and answers with the given
// fields for every note.
func setupSendNotesFields(t *testing.T, ctx *context.DnoteCtx, respFields *fields.Fields) (*[]sentRequest, func()) {
	db := ctx.DB

	database.MustExec(t, "inserting last max usn", db, "INSERT INTO system (key, value) VALUES (?, ?)", consts.SystemLastMaxUSN, 0)
	database.MustExec(t, "inserting b1", db, "INSERT INTO books (uuid, label, usn, deleted, dirty) VALUES (?, ?, ?, ?, ?)", "b1-uuid", "b1", 1, false, false)

	insert := func(uuid string, usn int, dirty bool, f, synced string) {
		database.MustExec(t, "inserting "+uuid, db,
			"INSERT INTO notes (uuid, book_uuid, usn, body, added_on, deleted, dirty, fields, synced_fields) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			uuid, "b1-uuid", usn, uuid+"-body", 1, false, dirty, f, synced)
	}
	// only fields changed
	insert("f1", 11, false, `{"a":"1","t":["x","y"]}`, `{"a":"0","t":["x"]}`)
	// only the body changed
	insert("f2", 12, true, `{"a":"1"}`, `{"a":"1"}`)
	// new note with fields
	insert("f3", 0, true, `{"s":"x"}`, `{}`)
	// nothing changed
	insert("f4", 13, false, `{"a":"1"}`, `{"a":"1"}`)
	// body and fields changed
	insert("f5", 14, true, `{}`, `{"gone":"1"}`)

	var reqs []sentRequest
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		req := sentRequest{method: r.Method, path: r.URL.Path, body: map[string]json.RawMessage{}}
		if len(b) > 0 {
			if err := json.Unmarshal(b, &req.body); err != nil {
				t.Fatalf("decoding %s: %v", b, err)
			}
		}
		reqs = append(reqs, req)

		uuid := strings.TrimPrefix(r.URL.Path, "/v3/notes/")
		if r.Method == "POST" {
			uuid = "server-" + strings.Trim(string(req.body["content"]), `"`)
		}

		resp := map[string]any{"result": testRespNote(uuid, respFields)}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Fatal(err)
		}
	}))
	ctx.APIEndpoint = ts.URL

	return &reqs, ts.Close
}

// testRespNote is a note in a response of the test server. A nil f leaves
// fields out, like a server without fields.
func testRespNote(uuid string, f *fields.Fields) map[string]any {
	ret := map[string]any{"uuid": uuid, "usn": 100}
	if f != nil {
		ret["fields"] = f
	}
	return ret
}

func requestsByPath(reqs []sentRequest) map[string]sentRequest {
	ret := map[string]sentRequest{}
	for _, r := range reqs {
		key := r.method + " " + r.path
		if r.method == "POST" {
			key += " " + string(r.body["content"])
		}
		ret[key] = r
	}
	return ret
}

func keys(m map[string]json.RawMessage) string {
	var ret []string
	for _, k := range []string{"add", "book_uuid", "content", "fields", "remove"} {
		if _, ok := m[k]; ok {
			ret = append(ret, k)
		}
	}
	return strings.Join(ret, ",")
}

func TestSendNotes_fields(t *testing.T) {
	ctx := context.InitTestCtx(t)
	testutils.Login(t, &ctx)

	serverFields := mustFields(t, `{"a":"1","t":["x","y"],"z":"from server"}`)
	reqs, done := setupSendNotesFields(t, &ctx, serverFields)
	defer done()

	tx, err := ctx.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sendNotes(ctx, tx, true); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	tx.Commit()

	got := requestsByPath(*reqs)
	assert.Equal(t, len(got), 4, fmt.Sprintf("requests: %v", *reqs))

	// only the change to the fields, never the body, book or whole map
	f1 := got["PATCH /v3/notes/f1"]
	assert.Equal(t, keys(f1.body), "add,fields", "f1 request keys")
	assert.Equal(t, string(f1.body["fields"]), `{"a":"1"}`, "f1 fields")
	assert.Equal(t, string(f1.body["add"]), `{"t":["y"]}`, "f1 add")

	// the body and book, and no fields
	f2 := got["PATCH /v3/notes/f2"]
	assert.Equal(t, keys(f2.body), "book_uuid,content", "f2 request keys")

	// a new note is created with all its fields
	f3 := got[`POST /v3/notes "f3-body"`]
	assert.Equal(t, string(f3.body["fields"]), `{"s":"x"}`, "f3 fields")

	// body and the removed key
	f5 := got["PATCH /v3/notes/f5"]
	assert.Equal(t, keys(f5.body), "book_uuid,content,fields", "f5 request keys")
	assert.Equal(t, string(f5.body["fields"]), `{"gone":null}`, "f5 fields")

	// the fields of sent notes become the server's, and are the new base
	for _, uuid := range []string{"f1", "f2", "server-f3-body", "f5"} {
		s := getLocalFieldsState(t, ctx.DB, uuid)
		assert.Equal(t, s.fields, serverFields.String(), uuid+" fields")
		assert.Equal(t, s.synced, serverFields.String(), uuid+" synced_fields")
		assert.Equal(t, s.dirty, false, uuid+" dirty")
	}

	// the note with nothing to send is left alone
	f4 := getLocalFieldsState(t, ctx.DB, "f4")
	assert.Equal(t, f4.fields, `{"a":"1"}`, "f4 fields")
	assert.Equal(t, f4.synced, `{"a":"1"}`, "f4 synced_fields")
}

func TestSendNotes_fieldsServerWithoutFields(t *testing.T) {
	ctx := context.InitTestCtx(t)
	testutils.Login(t, &ctx)

	reqs, done := setupSendNotesFields(t, &ctx, nil)
	defer done()

	tx, err := ctx.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sendNotes(ctx, tx, false); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	tx.Commit()

	got := requestsByPath(*reqs)
	assert.Equal(t, len(got), 3, fmt.Sprintf("only dirty notes are sent: %v", *reqs))

	// exactly the requests of a client without fields
	assert.Equal(t, keys(got["PATCH /v3/notes/f2"].body), "book_uuid,content", "f2 request keys")
	assert.Equal(t, keys(got["PATCH /v3/notes/f5"].body), "book_uuid,content", "f5 request keys")
	assert.Equal(t, keys(got[`POST /v3/notes "f3-body"`].body), "book_uuid,content", "f3 request keys")

	// field changes stay unsent
	for uuid, want := range map[string]localFieldsState{
		"f1":             {body: "f1-body", fields: `{"a":"1","t":["x","y"]}`, synced: `{"a":"0","t":["x"]}`},
		"server-f3-body": {body: "f3-body", fields: `{"s":"x"}`, synced: `{}`},
		"f5":             {body: "f5-body", fields: `{}`, synced: `{"gone":"1"}`},
	} {
		s := getLocalFieldsState(t, ctx.DB, uuid)
		assert.Equal(t, s.fields, want.fields, uuid+" fields")
		assert.Equal(t, s.synced, want.synced, uuid+" synced_fields")
	}

	n, err := countUnsentFields(ctx.DB)
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, n, 3, "notes with unsent field changes")
}
