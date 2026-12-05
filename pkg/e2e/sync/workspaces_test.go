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
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/credentials"
	cliDatabase "github.com/dnote/dnote/pkg/cli/database"
	clitest "github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	apitest "github.com/dnote/dnote/pkg/server/testutils"
	"gorm.io/gorm"
)

// newDevice returns another client of the server of env, with its own files.
func newDevice(t *testing.T, env testEnv) testEnv {
	tmpDir := t.TempDir()
	dnoteDir := filepath.Join(tmpDir, consts.DnoteDirName)
	if err := os.MkdirAll(dnoteDir, 0755); err != nil {
		t.Fatal(fmt.Errorf("creating dnote directory: %w", err))
	}

	db := cliDatabase.InitTestFileDBRaw(t, filepath.Join(dnoteDir, consts.DnoteDBFileName))
	updateConfigAPIEndpoint(t, tmpDir, env.Server.URL+"/api")

	return testEnv{
		DB: db,
		CmdOpts: clitest.RunDnoteCmdOptions{Env: []string{
			"XDG_CONFIG_HOME=" + tmpDir,
			"XDG_DATA_HOME=" + tmpDir,
			"XDG_CACHE_HOME=" + tmpDir,
		}},
		Server:   env.Server,
		ServerDB: env.ServerDB,
		TmpDir:   tmpDir,
	}
}

// loginShared logs in the user with the login that all workspaces share.
func loginShared(t *testing.T, env testEnv, user database.User) {
	session := apitest.SetupSession(env.ServerDB, user)
	// Every device gets its own session.
	session.Key = clitest.MustGenerateUUID(t)
	apitest.MustExec(t, env.ServerDB.Save(&session), "saving session")

	err := credentials.Write(context.Paths{Data: env.TmpDir}, credentials.Credentials{
		SessionKey:       session.Key,
		SessionKeyExpiry: session.ExpiresAt.Unix(),
	})
	if err != nil {
		t.Fatal(fmt.Errorf("writing credentials: %w", err))
	}
}

func withEnv(env testEnv, vars ...string) clitest.RunDnoteCmdOptions {
	return clitest.RunDnoteCmdOptions{Env: append(append([]string{}, env.CmdOpts.Env...), vars...)}
}

// runDnote runs a command and returns its output and error.
func runDnote(t *testing.T, opts clitest.RunDnoteCmdOptions, args ...string) (string, string, error) {
	t.Logf("running: dnote %s", strings.Join(args, " "))
	cmd, stderr, stdout, err := clitest.NewDnoteCmd(opts, cliBinaryName, args...)
	if err != nil {
		t.Fatal(fmt.Errorf("getting command: %w", err))
	}
	cmd.Stdin = strings.NewReader("")

	err = cmd.Run()
	t.Logf("\n%s%s", stdout, stderr)

	return stdout.String(), stderr.String(), err
}

func workspaceDB(t *testing.T, env testEnv, name string) *cliDatabase.DB {
	if name == "default" {
		return env.DB
	}

	db := clitest.MustOpenDatabase(t, filepath.Join(env.TmpDir, consts.DnoteDirName, "workspaces", name, consts.DnoteDBFileName))
	t.Cleanup(func() { db.Close() })

	return db
}

func systemValue(t *testing.T, db *cliDatabase.DB, key string) string {
	var ret string
	cliDatabase.MustScan(t, "getting "+key, db.QueryRow("SELECT value FROM system WHERE key = ?", key), &ret)
	return ret
}

// localNotes returns "book: body" of the notes in the database, sorted.
func localNotes(t *testing.T, db *cliDatabase.DB) []string {
	rows, err := db.Query("SELECT b.label, n.body FROM notes n INNER JOIN books b ON b.uuid = n.book_uuid WHERE NOT n.deleted ORDER BY b.label, n.body")
	if err != nil {
		t.Fatal(fmt.Errorf("querying notes: %w", err))
	}
	defer rows.Close()

	ret := []string{}
	for rows.Next() {
		var label, body string
		if err := rows.Scan(&label, &body); err != nil {
			t.Fatal(fmt.Errorf("scanning note: %w", err))
		}
		ret = append(ret, label+": "+body)
	}

	return ret
}

func serverWorkspace(t *testing.T, db *gorm.DB, user database.User, name string) database.Workspace {
	var ws database.Workspace
	apitest.MustExec(t, db.Where("user_id = ? AND name = ?", user.ID, name).First(&ws), "finding workspace "+name)
	return ws
}

// serverNotes returns "book: body" of the notes in the server workspace, sorted.
func serverNotes(t *testing.T, db *gorm.DB, ws database.Workspace) []string {
	var rows []struct {
		Label string
		Body  string
	}
	apitest.MustExec(t, db.Raw(`SELECT books.label, notes.body FROM notes
		INNER JOIN books ON books.uuid = notes.book_uuid
		WHERE books.workspace_id = ? AND NOT notes.deleted`, ws.ID).Scan(&rows), "finding notes")

	ret := []string{}
	for _, r := range rows {
		ret = append(ret, r.Label+": "+r.Body)
	}
	sort.Strings(ret)

	return ret
}

func TestWorkspaceSync(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	loginShared(t, env, user)

	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "workspace", "add", "diva")
	diva := serverWorkspace(t, env.ServerDB, user, "diva")
	divaDB := workspaceDB(t, env, "diva")
	assert.Equal(t, systemValue(t, divaDB, consts.SystemWorkspaceUUID), diva.UUID, "diva should be linked")

	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "js", "-c", "default note")
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "tasks", "-c", "diva note", "--workspace", "diva")

	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync")
	def := serverWorkspace(t, env.ServerDB, user, "default")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, def), []string{"js: default note"}, "server default after default sync")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, diva), []string{}, "server diva after default sync")

	_, stderr, err := runDnote(t, withEnv(env, "DNOTE_WORKSPACE=diva"), "sync")
	assert.Equal(t, err, nil, "syncing diva")
	assert.Equal(t, strings.Contains(stderr, "success (workspace: diva)"), true, "sync should name the workspace")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, def), []string{"js: default note"}, "server default after diva sync")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, diva), []string{"tasks: diva note"}, "server diva after diva sync")

	// A change on the server reaches only its workspace.
	var book database.Book
	apitest.MustExec(t, env.ServerDB.Where("workspace_id = ?", diva.ID).First(&book), "finding diva book")
	doHTTPReq(t, env, "POST", "/v3/notes?workspace="+diva.UUID, fmt.Sprintf(`{"book_uuid": %q, "content": "from the server"}`, book.UUID), "adding a note", user)

	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync")
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync", "--workspace", "diva")
	assert.DeepEqual(t, localNotes(t, env.DB), []string{"js: default note"}, "local default")
	assert.DeepEqual(t, localNotes(t, divaDB), []string{"tasks: diva note", "tasks: from the server"}, "local diva")

	assert.Equal(t, systemValue(t, env.DB, consts.SystemLastMaxUSN), "2", "default last_max_usn")
	assert.Equal(t, systemValue(t, divaDB, consts.SystemLastMaxUSN), "3", "diva last_max_usn")
	assert.Equal(t, serverWorkspace(t, env.ServerDB, user, "default").MaxUSN, 2, "server default max_usn")
	assert.Equal(t, serverWorkspace(t, env.ServerDB, user, "diva").MaxUSN, 3, "server diva max_usn")
}

func TestWorkspaceSync_twoDevices(t *testing.T) {
	d1 := setupTestEnv(t)
	user := setupUser(t, d1)
	loginShared(t, d1, user)
	d2 := newDevice(t, d1)
	loginShared(t, d2, user)

	clitest.RunDnoteCmd(t, d1.CmdOpts, cliBinaryName, "workspace", "add", "diva")
	clitest.RunDnoteCmd(t, d1.CmdOpts, cliBinaryName, "add", "tasks", "-c", "from d1", "--workspace", "diva")
	clitest.RunDnoteCmd(t, d1.CmdOpts, cliBinaryName, "sync", "--workspace", "diva")

	_, stderr, err := runDnote(t, d2.CmdOpts, "workspace", "add", "diva")
	assert.Equal(t, err, nil, "adding diva on d2")
	assert.Equal(t, strings.Contains(stderr, "syncs with the one on the server"), true, "d2 should link to the server workspace")
	assert.Equal(t, systemValue(t, workspaceDB(t, d2, "diva"), consts.SystemWorkspaceUUID), systemValue(t, workspaceDB(t, d1, "diva"), consts.SystemWorkspaceUUID), "same server workspace")

	clitest.RunDnoteCmd(t, d2.CmdOpts, cliBinaryName, "sync", "--workspace", "diva")
	clitest.RunDnoteCmd(t, d2.CmdOpts, cliBinaryName, "sync")
	assert.DeepEqual(t, localNotes(t, workspaceDB(t, d2, "diva")), []string{"tasks: from d1"}, "d2 diva")
	assert.DeepEqual(t, localNotes(t, d2.DB), []string{}, "d2 default")

	clitest.RunDnoteCmd(t, d2.CmdOpts, cliBinaryName, "add", "js", "-c", "from d2")
	clitest.RunDnoteCmd(t, d2.CmdOpts, cliBinaryName, "sync")
	clitest.RunDnoteCmd(t, d1.CmdOpts, cliBinaryName, "sync")
	clitest.RunDnoteCmd(t, d1.CmdOpts, cliBinaryName, "sync", "--workspace", "diva")
	assert.DeepEqual(t, localNotes(t, d1.DB), []string{"js: from d2"}, "d1 default")
	assert.DeepEqual(t, localNotes(t, workspaceDB(t, d1, "diva")), []string{"tasks: from d1"}, "d1 diva")
}

func TestWorkspaceSync_all(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	loginShared(t, env, user)

	for _, name := range []string{"diva", "gone", "rogg"} {
		clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "workspace", "add", name)
		clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "js", "-c", name+" note", "--workspace", name)
	}
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "js", "-c", "default note")

	a := app.NewTest()
	a.DB = env.ServerDB
	_, err := a.DeleteWorkspace(user.ID, serverWorkspace(t, env.ServerDB, user, "gone").UUID, true)
	assert.Equal(t, err, nil, "removing gone from the server")

	_, stderr, err := runDnote(t, env.CmdOpts, "sync", "--all")
	assert.NotEqual(t, err, nil, "sync --all should fail when a workspace fails")
	assert.Equal(t, strings.Contains(stderr, "gone: workspace gone is gone from the server"), true, "should report the failed workspace")
	assert.Equal(t, strings.Contains(stderr, "failed to sync 1 of 4 workspaces: gone"), true, "should sum up")
	for _, name := range []string{"default", "diva", "rogg"} {
		assert.Equal(t, strings.Contains(stderr, name+": success"), true, name+" should sync")
		assert.DeepEqual(t, serverNotes(t, env.ServerDB, serverWorkspace(t, env.ServerDB, user, name)), []string{"js: " + name + " note"}, "server "+name)
	}
}

// oldServer returns a server in front of the server of env that acts like
// a server from before workspaces.
func oldServer(t *testing.T, env testEnv) *httptest.Server {
	target, err := url.Parse(env.Server.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = func(res *http.Response) error {
		if !strings.HasSuffix(res.Request.URL.Path, "/v3/sync/state") {
			return nil
		}

		var body map[string]any
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			return err
		}
		res.Body.Close()
		delete(body, "features")
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		res.Body = io.NopCloser(bytes.NewReader(b))
		res.ContentLength = int64(len(b))
		res.Header.Set("Content-Length", strconv.Itoa(len(b)))
		return nil
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/v3/workspaces") {
			http.NotFound(w, r)
			return
		}

		q := r.URL.Query()
		q.Del("workspace")
		r.URL.RawQuery = q.Encode()
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	return server
}

func TestWorkspaceSync_oldServer(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	loginShared(t, env, user)
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "workspace", "add", "diva")
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "js", "-c", "default note")
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "tasks", "-c", "diva note", "--workspace", "diva")

	updateConfigAPIEndpoint(t, env.TmpDir, oldServer(t, env).URL+"/api")

	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync")
	_, stderr, err := runDnote(t, env.CmdOpts, "sync", "--workspace", "diva")
	assert.NotEqual(t, err, nil, "diva sync should fail")
	assert.Equal(t, strings.Contains(stderr, "the server doesn't support workspaces"), true, "should say the server doesn't support workspaces")

	_, stderr, err = runDnote(t, env.CmdOpts, "workspace", "add", "rogg")
	assert.NotEqual(t, err, nil, "adding a workspace should fail")
	assert.Equal(t, strings.Contains(stderr, "the server doesn't support workspaces"), true, "add should say the server doesn't support workspaces")

	def := serverWorkspace(t, env.ServerDB, user, "default")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, def), []string{"js: default note"}, "server default")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, serverWorkspace(t, env.ServerDB, user, "diva")), []string{}, "server diva")
	divaDB := workspaceDB(t, env, "diva")
	assert.DeepEqual(t, localNotes(t, divaDB), []string{"tasks: diva note"}, "local diva")
	var dirty int
	cliDatabase.MustScan(t, "counting dirty notes", divaDB.QueryRow("SELECT count(*) FROM notes WHERE dirty"), &dirty)
	assert.Equal(t, dirty, 1, "diva note should still be unsent")
}

// requestLog is a server in front of the server of env that records the
// paths and queries of requests.
type requestLog struct {
	mu   stdsync.Mutex
	urls []string
}

func (l *requestLog) server(t *testing.T, env testEnv) *httptest.Server {
	target, err := url.Parse(env.Server.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		l.urls = append(l.urls, r.URL.RequestURI())
		l.mu.Unlock()
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	return server
}

func (l *requestLog) fragments() []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	var ret []string
	for _, u := range l.urls {
		if strings.Contains(u, "/v3/sync/fragment") {
			ret = append(ret, u)
		}
	}
	return ret
}

// TestWorkspaceSync_serverMigration makes sure that a client keeps syncing
// incrementally after the server moves to workspaces.
func TestWorkspaceSync_serverMigration(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUserAndLogin(t, env)
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "js", "-c", "one")
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "css", "-c", "two")
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync")
	lastSyncAt := systemValue(t, env.DB, consts.SystemLastSyncAt)
	assert.Equal(t, systemValue(t, env.DB, consts.SystemLastMaxUSN), "4", "last_max_usn before migrating")

	// The server sets full_sync_before from the real time, which is after
	// the time of the test server's clock, so move it before the last sync.
	apitest.MustExec(t, env.ServerDB.Exec("UPDATE workspaces SET full_sync_before = 1"), "setting full_sync_before")

	// Put the server back to how it was before workspaces, then migrate it.
	def := serverWorkspace(t, env.ServerDB, user, "default")
	apitest.MustExec(t, env.ServerDB.Exec("UPDATE users SET max_usn = ?, full_sync_before = ? WHERE id = ?", def.MaxUSN, def.FullSyncBefore, user.ID), "restoring users")
	apitest.MustExec(t, env.ServerDB.Exec("UPDATE books SET workspace_id = NULL"), "clearing workspace_id")
	apitest.MustExec(t, env.ServerDB.Exec("DELETE FROM workspaces"), "deleting workspaces")
	apitest.MustExec(t, env.ServerDB.Exec("DELETE FROM schema_migrations WHERE version = 103"), "forgetting the migration")
	if err := database.Migrate(env.ServerDB); err != nil {
		t.Fatal(fmt.Errorf("migrating: %w", err))
	}

	migrated := serverWorkspace(t, env.ServerDB, user, "default")
	assert.Equal(t, migrated.MaxUSN, def.MaxUSN, "migrated max_usn")
	assert.Equal(t, migrated.FullSyncBefore, def.FullSyncBefore, "migrated full_sync_before")
	assert.NotEqual(t, migrated.UUID, def.UUID, "the migration makes a new workspace")

	var log requestLog
	updateConfigAPIEndpoint(t, env.TmpDir, log.server(t, env).URL+"/api")

	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync")
	assert.DeepEqual(t, log.fragments(), []string(nil), "nothing new to get")
	assert.Equal(t, systemValue(t, env.DB, consts.SystemLastMaxUSN), "4", "last_max_usn after migrating")
	assert.Equal(t, systemValue(t, env.DB, consts.SystemLastSyncAt), lastSyncAt, "no full sync")
	assert.DeepEqual(t, localNotes(t, env.DB), []string{"css: two", "js: one"}, "local notes")

	var book database.Book
	apitest.MustExec(t, env.ServerDB.Where("label = ?", "js").First(&book), "finding book")
	apiCreateNote(t, env, user, book.UUID, "three", "adding a note")
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync")
	assert.DeepEqual(t, log.fragments(), []string{"/api/v3/sync/fragment?after_usn=4", "/api/v3/sync/fragment?after_usn=5"}, "incremental sync")
	assert.DeepEqual(t, localNotes(t, env.DB), []string{"css: two", "js: one", "js: three"}, "local notes after the server adds one")
}

// TestWorkspaceSync_token checks a token that only works in one workspace,
// as an API-token login in that workspace's database.
func TestWorkspaceSync_token(t *testing.T) {
	env := setupTestEnv(t)
	user := setupUser(t, env)
	loginShared(t, env, user)
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "workspace", "add", "diva")
	diva := serverWorkspace(t, env.ServerDB, user, "diva")

	a := app.NewTest()
	a.DB = env.ServerDB
	_, token, err := a.CreateAPIToken(user.ID, "agent", database.APITokenScopes, 0, diva.UUID)
	assert.Equal(t, err, nil, "creating token")
	divaDB := workspaceDB(t, env, "diva")
	cliDatabase.MustExec(t, "saving token", divaDB, "INSERT INTO system (key, value) VALUES (?, ?)", consts.SystemSessionKey, token)
	cliDatabase.MustExec(t, "saving token expiry", divaDB, "INSERT INTO system (key, value) VALUES (?, ?)", consts.SystemSessionKeyExpiry, "4102444800")

	agent := withEnv(env, "DNOTE_WORKSPACE=diva")
	clitest.RunDnoteCmd(t, agent, cliBinaryName, "add", "tasks", "-c", "by the agent")
	clitest.RunDnoteCmd(t, agent, cliBinaryName, "sync")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, diva), []string{"tasks: by the agent"}, "server diva")

	// With diva as the workspace setting, the token is used without the variable.
	clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "config", "set", "workspace", "diva")

	_, stderr, err := runDnote(t, env.CmdOpts, "config", "set", "workspace", "default")
	assert.NotEqual(t, err, nil, "changing the setting with the token")
	assert.Equal(t, strings.Contains(stderr, "token that only works in one workspace"), true, "config set should name the token")
	_, stderr, err = runDnote(t, env.CmdOpts, "sync", "--all")
	assert.NotEqual(t, err, nil, "sync --all with the token")
	assert.Equal(t, strings.Contains(stderr, "token that only works in one workspace"), true, "sync --all should name the token")
	_, stderr, err = runDnote(t, env.CmdOpts, "workspace", "add", "rogg")
	assert.NotEqual(t, err, nil, "adding a workspace with the token")
	assert.Equal(t, strings.Contains(stderr, "only works in one workspace"), true, "workspace add should name the token")

	// The token can't sync another workspace, even when its database says so.
	def := serverWorkspace(t, env.ServerDB, user, "default")
	cliDatabase.MustExec(t, "pointing diva at default", divaDB, "UPDATE system SET value = ? WHERE key = ?", def.UUID, consts.SystemWorkspaceUUID)
	_, _, err = runDnote(t, env.CmdOpts, "sync")
	assert.NotEqual(t, err, nil, "syncing default with the token")
	assert.DeepEqual(t, serverNotes(t, env.ServerDB, def), []string{}, "server default")
}

// TestWorkspaceSync_converge makes random changes in two workspaces on two
// devices and on the server, and syncs them in a random order. In the end,
// every copy of a workspace has the same notes, and no note leaves its
// workspace.
func TestWorkspaceSync_converge(t *testing.T) {
	for _, seed := range []int64{1, 2, 3} {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			testWorkspaceConverge(t, seed)
		})
	}
}

func testWorkspaceConverge(t *testing.T, seed int64) {
	r := rand.New(rand.NewSource(seed))
	workspaces := []string{"default", "diva"}
	books := []string{"a", "b"}

	d1 := setupTestEnv(t)
	user := setupUser(t, d1)
	loginShared(t, d1, user)
	d2 := newDevice(t, d1)
	loginShared(t, d2, user)
	devices := []testEnv{d1, d2}

	clitest.RunDnoteCmd(t, d1.CmdOpts, cliBinaryName, "workspace", "add", "diva")
	clitest.RunDnoteCmd(t, d2.CmdOpts, cliBinaryName, "workspace", "add", "diva")

	a := app.NewTest()
	a.DB = d1.ServerDB

	pick := func(n int) int { return r.Intn(n) }
	count := 0
	randomNote := func(db *cliDatabase.DB) (int, bool) {
		var ids []int
		rows, err := db.Query("SELECT rowid FROM notes WHERE NOT deleted ORDER BY rowid")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) == 0 {
			return 0, false
		}
		return ids[pick(len(ids))], true
	}
	sync := func(d testEnv, ws string) {
		clitest.RunDnoteCmd(t, d.CmdOpts, cliBinaryName, "sync", "-y", "--workspace", ws)
	}

	for range 40 {
		d := devices[pick(len(devices))]
		ws := workspaces[pick(len(workspaces))]
		count++
		body := fmt.Sprintf("%s %d", ws, count)

		switch pick(5) {
		case 0:
			clitest.RunDnoteCmd(t, d.CmdOpts, cliBinaryName, "add", books[pick(len(books))], "-c", body, "--workspace", ws)
		case 1:
			if id, ok := randomNote(workspaceDB(t, d, ws)); ok {
				clitest.RunDnoteCmd(t, d.CmdOpts, cliBinaryName, "edit", strconv.Itoa(id), "-c", body, "--workspace", ws)
			}
		case 2:
			if id, ok := randomNote(workspaceDB(t, d, ws)); ok {
				clitest.RunDnoteCmd(t, d.CmdOpts, cliBinaryName, "remove", strconv.Itoa(id), "-y", "--workspace", ws)
			}
		case 3:
			// A change on the server, such as from MCP.
			sws := serverWorkspace(t, d1.ServerDB, user, ws)
			label := books[pick(len(books))]
			book, ok, err := a.GetBookByLabel(sws, label)
			assert.Equal(t, err, nil, "finding book")
			if !ok {
				book, err = a.CreateBook(sws, label)
				assert.Equal(t, err, nil, "creating book")
			}
			_, err = a.CreateNote(user, sws, book.UUID, body, nil, nil, "")
			assert.Equal(t, err, nil, "creating note")
		default:
			sync(d, ws)
		}
	}

	for range 2 {
		for _, d := range devices {
			for _, ws := range workspaces {
				sync(d, ws)
			}
		}
	}

	for _, ws := range workspaces {
		want := serverNotes(t, d1.ServerDB, serverWorkspace(t, d1.ServerDB, user, ws))
		for _, note := range want {
			if !strings.Contains(note, ": "+ws+" ") {
				t.Errorf("workspace %s has a note from another workspace: %s", ws, note)
			}
		}

		for i, d := range devices {
			assert.DeepEqual(t, localNotes(t, workspaceDB(t, d, ws)), want, fmt.Sprintf("device %d workspace %s", i+1, ws))
		}
	}
}
