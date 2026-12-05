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
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	cliDatabase "github.com/dnote/dnote/pkg/cli/database"
	clitest "github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/dnote/dnote/pkg/fields"
	"github.com/dnote/dnote/pkg/server/database"
	apitest "github.com/dnote/dnote/pkg/server/testutils"
)

// fieldsClient is one device with its own CLI database, syncing with the
// server of env.
type fieldsClient struct {
	name   string
	dbPath string
	db     *cliDatabase.DB
}

func newFieldsClient(t *testing.T, env testEnv, user database.User, name string) *fieldsClient {
	t.Helper()

	c := &fieldsClient{name: name, dbPath: filepath.Join(t.TempDir(), name+".db")}
	// Any command creates and migrates the database.
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "--dbPath", c.dbPath, "view")
	c.db = clitest.MustOpenDatabase(t, c.dbPath)
	t.Cleanup(func() { c.db.Close() })
	login(t, c.db, env.ServerDB, user)

	return c
}

func (c *fieldsClient) run(t *testing.T, env testEnv, args ...string) string {
	t.Helper()
	return clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, append([]string{"--dbPath", c.dbPath}, args...)...)
}

func (c *fieldsClient) sync(t *testing.T, env testEnv) string {
	t.Helper()
	return c.run(t, env, "sync")
}

// trySync syncs and returns the error instead of failing the test.
func (c *fieldsClient) trySync(env testEnv) (string, error) {
	cmd, stderr, stdout, err := clitest.NewDnoteCmd(env.CmdOpts, cliBinaryName, "--dbPath", c.dbPath, "sync")
	if err != nil {
		return "", err
	}
	err = cmd.Run()
	return stdout.String() + stderr.String(), err
}

// noteUUID returns the uuid of the note whose body starts with prefix.
func (c *fieldsClient) noteUUID(t *testing.T, prefix string) string {
	t.Helper()
	var uuid string
	cliDatabase.MustScan(t, "finding note "+prefix, c.db.QueryRow("SELECT uuid FROM notes WHERE body LIKE ? AND NOT deleted", prefix+"%"), &uuid)
	return uuid
}

// editFields changes the fields of a note locally, as a field command does.
func (c *fieldsClient) editFields(t *testing.T, uuid string, p fields.Patch, dirty bool) {
	t.Helper()
	cur := c.fields(t, uuid)
	next := fields.Apply(mustParseFields(t, cur.fields), p)
	cliDatabase.MustExec(t, "editing fields", c.db, "UPDATE notes SET fields = ?, dirty = dirty OR ? WHERE uuid = ?", next.String(), dirty, uuid)
}

type noteFieldsState struct {
	body   string
	fields string
	synced string
}

func (c *fieldsClient) fields(t *testing.T, uuid string) noteFieldsState {
	t.Helper()
	var s noteFieldsState
	cliDatabase.MustScan(t, "scanning note fields", c.db.QueryRow("SELECT body, fields, synced_fields FROM notes WHERE uuid = ?", uuid), &s.body, &s.fields, &s.synced)
	return s
}

func mustParseFields(t *testing.T, s string) fields.Fields {
	t.Helper()
	f, err := fields.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func serverNote(t *testing.T, env testEnv, uuid string) database.Note {
	t.Helper()
	var n database.Note
	apitest.MustExec(t, env.ServerDB.Where("uuid = ?", uuid).First(&n), "finding server note")
	return n
}

func setValue(s string) *fields.Value {
	v := fields.String(s)
	return &v
}

func setPatch(k, v string) fields.Patch {
	return fields.Patch{Set: map[string]*fields.Value{k: setValue(v)}}
}

// setupFieldsNote makes a note on client a and syncs it to the server.
func setupFieldsNote(t *testing.T, env testEnv, a *fieldsClient, body string) string {
	t.Helper()
	a.run(t, env, "add", "tasks", "-c", body)
	a.sync(t, env)
	return a.noteUUID(t, body)
}

func TestSyncFields_pushAndPull(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")
	b := newFieldsClient(t, env, user, "b")

	uuid := setupFieldsNote(t, env, a, "task 1")
	b.sync(t, env)

	// a field change alone, without a body change, is sent
	a.editFields(t, uuid, fields.Patch{
		Set: map[string]*fields.Value{"status": setValue("ready")},
		Add: map[string][]string{"tags": {"interop"}},
	}, false)
	a.sync(t, env)

	want := `{"status":"ready","tags":["interop"]}`
	assert.Equal(t, serverNote(t, env, uuid).Fields, want, "server fields after a's push")
	assert.Equal(t, a.fields(t, uuid), noteFieldsState{body: "task 1", fields: want, synced: want}, "a after push")

	// and pulled by the other device
	b.sync(t, env)
	assert.Equal(t, b.fields(t, uuid), noteFieldsState{body: "task 1", fields: want, synced: want}, "b after pull")

	// syncing again changes nothing
	usn := serverNote(t, env, uuid).USN
	a.sync(t, env)
	b.sync(t, env)
	assert.Equal(t, serverNote(t, env, uuid).USN, usn, "nothing more to send")
}

// TestSyncFields_cliFlags changes fields with the CLI flags on one device
// and finds the note by them on another.
func TestSyncFields_cliFlags(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")
	b := newFieldsClient(t, env, user, "b")

	a.run(t, env, "add", "tasks", "-c", "task 1", "--set", "status=inbox", "--add", "tags=bgp")
	a.run(t, env, "add", "tasks", "-c", "task 2")
	a.sync(t, env)
	uuid := a.noteUUID(t, "task 1")
	b.sync(t, env)

	a.run(t, env, "edit", "1", "--set", "status=ready", "--add", "tags=rib")
	b.run(t, env, "edit", "1", "--add", "tags=fsm")
	a.sync(t, env)
	b.sync(t, env)
	a.sync(t, env)

	want := `{"status":"ready","tags":["bgp","rib","fsm"]}`
	assert.Equal(t, serverNote(t, env, uuid).Fields, want, "server fields")
	assert.Equal(t, a.fields(t, uuid).fields, want, "a fields")
	assert.Equal(t, b.fields(t, uuid).fields, want, "b fields")

	for _, c := range []*fieldsClient{a, b} {
		out := c.run(t, env, "find", "--where", "status=ready", "--where", "tags=fsm", "--json")
		assert.Equal(t, strings.Contains(out, uuid) && !strings.Contains(out, "task 2"), true, c.name+" find --where: "+out)
	}
}

func TestSyncFields_newNoteWithFields(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")

	a.run(t, env, "add", "tasks", "-c", "new task")
	uuid := a.noteUUID(t, "new task")
	a.editFields(t, uuid, setPatch("status", "inbox"), true)
	a.sync(t, env)

	uuid = a.noteUUID(t, "new task")
	assert.Equal(t, serverNote(t, env, uuid).Fields, `{"status":"inbox"}`, "server fields of the created note")
	assert.Equal(t, a.fields(t, uuid).synced, `{"status":"inbox"}`, "synced_fields")
}

func TestSyncFields_serverChange(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")
	uuid := setupFieldsNote(t, env, a, "task 1")

	// another app moves the card on the server while a changes another key
	apiPatchNote(t, env, user, uuid, `{"fields": {"status": "review"}}`, "moving the card")
	a.editFields(t, uuid, setPatch("priority", "p1"), false)
	a.sync(t, env)

	want := `{"priority":"p1","status":"review"}`
	assert.Equal(t, serverNote(t, env, uuid).Fields, want, "server keeps both changes")
	assert.Equal(t, a.fields(t, uuid).fields, want, "a keeps both changes")
}

func TestSyncFields_differentKeysOnTwoDevices(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")
	b := newFieldsClient(t, env, user, "b")
	uuid := setupFieldsNote(t, env, a, "task 1")
	b.sync(t, env)

	a.editFields(t, uuid, setPatch("status", "doing"), true)
	b.editFields(t, uuid, setPatch("priority", "p0"), false)
	a.sync(t, env)
	b.sync(t, env)
	a.sync(t, env)

	want := `{"priority":"p0","status":"doing"}`
	assert.Equal(t, serverNote(t, env, uuid).Fields, want, "server")
	assert.Equal(t, a.fields(t, uuid).fields, want, "a")
	assert.Equal(t, b.fields(t, uuid).fields, want, "b")
	assert.Equal(t, a.fields(t, uuid).body, "task 1", "no conflict in the body")
	assert.Equal(t, b.fields(t, uuid).body, "task 1", "no conflict in the body")
}

func TestSyncFields_listsMerge(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")
	b := newFieldsClient(t, env, user, "b")
	uuid := setupFieldsNote(t, env, a, "task 1")
	a.editFields(t, uuid, fields.Patch{Add: map[string][]string{"tags": {"x", "y"}}}, false)
	a.sync(t, env)
	b.sync(t, env)

	a.editFields(t, uuid, fields.Patch{Add: map[string][]string{"tags": {"a"}}, Remove: map[string][]string{"tags": {"x"}}}, false)
	b.editFields(t, uuid, fields.Patch{Add: map[string][]string{"tags": {"b"}}}, false)
	a.sync(t, env)
	b.sync(t, env)
	a.sync(t, env)

	want := `{"tags":["y","a","b"]}`
	assert.Equal(t, serverNote(t, env, uuid).Fields, want, "server")
	assert.Equal(t, a.fields(t, uuid).fields, want, "a")
	assert.Equal(t, b.fields(t, uuid).fields, want, "b")
}

func TestSyncFields_conflict(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")
	b := newFieldsClient(t, env, user, "b")
	uuid := setupFieldsNote(t, env, a, "task 1")
	b.sync(t, env)

	a.editFields(t, uuid, setPatch("status", "done"), false)
	b.editFields(t, uuid, setPatch("status", "rejected"), false)
	a.sync(t, env)
	b.sync(t, env)
	a.sync(t, env)

	wantBody := "<<<<<<< Local\nstatus: rejected\n=======\nstatus: done\n>>>>>>> Server\n\ntask 1"
	for _, c := range []*fieldsClient{a, b} {
		s := c.fields(t, uuid)
		assert.Equal(t, s.fields, `{"status":"done"}`, c.name+": the first change to reach the server wins")
		assert.Equal(t, s.body, wantBody, c.name+": the other value is kept in the body")
	}
	assert.Equal(t, serverNote(t, env, uuid).Body, wantBody, "server body")
}

func TestSyncFields_oldClient(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	a := newFieldsClient(t, env, user, "a")
	uuid := setupFieldsNote(t, env, a, "task 1")
	a.editFields(t, uuid, setPatch("status", "ready"), false)
	a.sync(t, env)

	// a client without fields edits the body: it sends book and content only
	apiPatchNote(t, env, user, uuid, fmt.Sprintf(`{"book_uuid": "%s", "content": "task 1 edited"}`, serverNote(t, env, uuid).BookUUID), "old client edit")

	assert.Equal(t, serverNote(t, env, uuid).Fields, `{"status":"ready"}`, "fields survive an old client's edit")

	a.sync(t, env)
	assert.Equal(t, a.fields(t, uuid), noteFieldsState{body: "task 1 edited", fields: `{"status":"ready"}`, synced: `{"status":"ready"}`}, "a after pulling the old client's edit")
}

// stripJSONKeys removes the keys from every object in v.
func stripJSONKeys(v any, keys ...string) {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range keys {
			delete(x, k)
		}
		for _, child := range x {
			stripJSONKeys(child, keys...)
		}
	case []any:
		for _, child := range x {
			stripJSONKeys(child, keys...)
		}
	}
}

// rewriteJSON returns b with the keys removed, or b as is if it is not JSON.
func rewriteJSON(b []byte, keys ...string) []byte {
	var v any
	if len(bytes.TrimSpace(b)) == 0 || json.Unmarshal(b, &v) != nil {
		return b
	}
	stripJSONKeys(v, keys...)
	out, err := json.Marshal(v)
	if err != nil {
		return b
	}
	return out
}

// proxy forwards requests to target. With old set, it behaves like a server
// older than fields: it drops fields from requests and from responses, and
// announces no features. With failRate above 0, it fails that share of note
// updates, either before the request reaches the server or after the server
// applied it, when only the response is lost.
type proxy struct {
	target   string
	mu       sync.Mutex
	old      bool
	failRate float64
	rand     *rand.Rand
	// failures counts the injected failures.
	failures int
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	p.mu.Lock()
	old := p.old
	failBefore, failAfter := false, false
	if p.failRate > 0 && r.Method == "PATCH" && strings.Contains(r.URL.Path, "/v3/notes/") {
		x := p.rand.Float64()
		failBefore = x < p.failRate/2
		failAfter = !failBefore && x < p.failRate
	}
	if failBefore || failAfter {
		p.failures++
	}
	p.mu.Unlock()

	if failBefore {
		http.Error(w, "injected failure before the server", http.StatusInternalServerError)
		return
	}

	if old {
		body = rewriteJSON(body, "fields", "add", "remove")
	}

	req, err := http.NewRequest(r.Method, p.target+r.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header = r.Header.Clone()
	req.ContentLength = int64(len(body))

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer res.Body.Close()

	resBody, err := io.ReadAll(res.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	if failAfter {
		http.Error(w, "injected failure after the server", http.StatusInternalServerError)
		return
	}

	if old {
		resBody = rewriteJSON(resBody, "fields", "features")
	}

	for k, vs := range res.Header {
		if k == "Content-Length" {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	w.Write(resBody)
}

// useProxy points the CLI config of env at a proxy in front of its server.
func useProxy(t *testing.T, env testEnv, p *proxy) {
	t.Helper()
	p.target = env.Server.URL
	ts := httptest.NewServer(p)
	t.Cleanup(ts.Close)
	updateConfigAPIEndpoint(t, env.TmpDir, ts.URL+"/api")
}

func TestSyncFields_oldServer(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	p := &proxy{old: true}
	useProxy(t, env, p)

	a := newFieldsClient(t, env, user, "a")
	uuid := setupFieldsNote(t, env, a, "task 1")

	// a field change and a body change on a server without fields
	a.editFields(t, uuid, setPatch("status", "ready"), false)
	cliDatabase.MustExec(t, "editing body", a.db, "UPDATE notes SET body = ?, dirty = ? WHERE uuid = ?", "task 1 edited", true, uuid)
	out, err := a.trySync(env)
	if err != nil {
		t.Fatalf("sync with an old server should succeed: %v\n%s", err, out)
	}

	assert.Equal(t, strings.Contains(out, "does not support note fields"), true, "warning in: "+out)
	n := serverNote(t, env, uuid)
	assert.Equal(t, n.Body, "task 1 edited", "the body syncs as before")
	assert.Equal(t, n.Fields, "{}", "the old server got no fields")
	assert.Equal(t, a.fields(t, uuid), noteFieldsState{body: "task 1 edited", fields: `{"status":"ready"}`, synced: `{}`}, "the field change waits")

	// a pull from the old server keeps the waiting field change
	apiPatchNote(t, env, user, uuid, `{"content": "task 1 edited on the server"}`, "server edit")
	a.sync(t, env)
	assert.Equal(t, a.fields(t, uuid), noteFieldsState{body: "task 1 edited on the server", fields: `{"status":"ready"}`, synced: `{}`}, "after pulling from the old server")

	// once the server supports fields, the waiting change is sent
	p.mu.Lock()
	p.old = false
	p.mu.Unlock()
	out, err = a.trySync(env)
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	assert.Equal(t, strings.Contains(out, "does not support note fields"), false, "no warning in: "+out)
	assert.Equal(t, serverNote(t, env, uuid).Fields, `{"status":"ready"}`, "sent after the server upgrade")
	assert.Equal(t, a.fields(t, uuid).synced, `{"status":"ready"}`, "synced_fields after the upgrade")
}

// TestSyncFields_converge makes random edits of bodies and fields on three
// devices and on the server, and syncs the devices in a random order while a
// share of the pushes fail. Once every device has synced, all of them must
// have the same notes as the server.
func TestSyncFields_converge(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			testSyncFieldsConverge(t, seed)
		})
	}
}

func testSyncFieldsConverge(t *testing.T, seed int64) {
	r := rand.New(rand.NewSource(seed))

	env := setupTestEnv(t)
	user := setupUser(t, env)
	p := &proxy{rand: rand.New(rand.NewSource(seed * 7))}
	useProxy(t, env, p)

	clients := []*fieldsClient{
		newFieldsClient(t, env, user, "a"),
		newFieldsClient(t, env, user, "b"),
		newFieldsClient(t, env, user, "c"),
	}

	var uuids []string
	for i := 0; i < 3; i++ {
		uuids = append(uuids, setupFieldsNote(t, env, clients[0], fmt.Sprintf("note %d", i)))
	}
	for _, c := range clients {
		c.sync(t, env)
	}

	p.mu.Lock()
	p.failRate = 0.2
	p.mu.Unlock()

	keys := []string{"status", "priority", "tags"}
	values := []string{"x", "y", "z"}
	randomPatch := func() fields.Patch {
		k := keys[r.Intn(len(keys))]
		v := values[r.Intn(len(values))]
		switch r.Intn(4) {
		case 0:
			return setPatch(k, v)
		case 1:
			return fields.Patch{Set: map[string]*fields.Value{k: nil}}
		case 2:
			return fields.Patch{Add: map[string][]string{k: {v}}}
		default:
			return fields.Patch{Remove: map[string][]string{k: {v}}}
		}
	}

	failedSyncs := 0
	for step := 0; step < 150; step++ {
		c := clients[r.Intn(len(clients))]
		uuid := uuids[r.Intn(len(uuids))]

		switch r.Intn(5) {
		case 0, 1:
			c.editFields(t, uuid, randomPatch(), r.Intn(2) == 0)
		case 2:
			cliDatabase.MustExec(t, "editing body", c.db, "UPDATE notes SET body = body || ?, dirty = ? WHERE uuid = ?", fmt.Sprintf(" %s%d", c.name, step), true, uuid)
		case 3:
			b, err := json.Marshal(randomPatch())
			if err != nil {
				t.Fatal(err)
			}
			// Straight to the server, like another app. Patches that
			// leave too many items or keys are refused; that's fine.
			req := apitest.MakeReq(env.Server.URL+"/api", "PATCH", "/v3/notes/"+uuid, string(b))
			res := apitest.HTTPAuthDo(t, env.ServerDB, req, user)
			res.Body.Close()
		default:
			// A failed sync rolls back and is retried by a later one.
			if _, err := c.trySync(env); err != nil {
				failedSyncs++
			}
		}
	}

	p.mu.Lock()
	p.failRate = 0
	failures := p.failures
	p.mu.Unlock()
	t.Logf("%d injected failures, %d failed syncs", failures, failedSyncs)
	if failures == 0 || failedSyncs == 0 {
		t.Fatalf("the test injected %d failures and saw %d failed syncs: it tests nothing", failures, failedSyncs)
	}

	for round := 0; round < 2; round++ {
		for _, c := range clients {
			c.sync(t, env)
		}
	}

	// every device has the server's notes, with nothing left to send
	type noteState struct{ Body, Fields string }
	var serverNotes []database.Note
	apitest.MustExec(t, env.ServerDB.Where("deleted = ?", false).Find(&serverNotes), "finding server notes")
	want := map[string]noteState{}
	for _, n := range serverNotes {
		want[n.UUID] = noteState{n.Body, n.Fields}
		if err := mustParseFields(t, n.Fields).Validate(); err != nil {
			t.Errorf("server note %s has invalid fields %s: %v", n.UUID, n.Fields, err)
		}
	}

	for _, c := range clients {
		got := map[string]noteState{}
		rows, err := c.db.Query("SELECT uuid, body, fields, synced_fields, dirty FROM notes WHERE NOT deleted")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var uuid, body, f, synced string
			var dirty bool
			if err := rows.Scan(&uuid, &body, &f, &synced, &dirty); err != nil {
				t.Fatal(err)
			}
			got[uuid] = noteState{body, f}
			if f != synced || dirty {
				t.Errorf("%s: note %s still has changes to send: dirty %v, fields %s, synced %s", c.name, uuid, dirty, f, synced)
			}
		}
		rows.Close()

		assert.DeepEqual(t, got, want, c.name+" should have the server's notes")
	}

	// the server's field index matches its fields
	var indexed []struct {
		UUID  string
		Key   string
		Value string
	}
	apitest.MustExec(t, env.ServerDB.Raw(`SELECT notes.uuid, v.key, v.value FROM note_field_values v INNER JOIN notes ON notes.id = v.note_id`).Scan(&indexed), "reading note_field_values")
	var gotIndex, wantIndex []string
	for _, i := range indexed {
		gotIndex = append(gotIndex, i.UUID+" "+i.Key+"="+i.Value)
	}
	for _, n := range serverNotes {
		f := mustParseFields(t, n.Fields)
		for _, k := range f.Keys() {
			v := f[k]
			if v.IsList() {
				for _, item := range v.Items() {
					wantIndex = append(wantIndex, n.UUID+" "+k+"="+item)
				}
			} else {
				wantIndex = append(wantIndex, n.UUID+" "+k+"="+v.Str())
			}
		}
	}
	sort.Strings(gotIndex)
	sort.Strings(wantIndex)
	assert.DeepEqual(t, gotIndex, wantIndex, "note_field_values should match notes.fields")
}
