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

package integ

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/dnote/dnote/pkg/cli/utils"
)

func workspaceDBPath(testDir, name string) string {
	if name == "default" {
		return filepath.Join(testDir, consts.DnoteDirName, consts.DnoteDBFileName)
	}

	return filepath.Join(testDir, consts.DnoteDirName, "workspaces", name, consts.DnoteDBFileName)
}

// bookNames returns the books in the workspace's database.
func bookNames(t *testing.T, testDir, name string) []string {
	db := testutils.MustOpenDatabase(t, workspaceDBPath(testDir, name))
	defer db.Close()

	rows, err := db.Query("SELECT label FROM books WHERE NOT deleted ORDER BY label")
	if err != nil {
		t.Fatal(fmt.Errorf("querying books: %w", err))
	}
	defer rows.Close()

	ret := []string{}
	for rows.Next() {
		var label string
		if err := rows.Scan(&label); err != nil {
			t.Fatal(fmt.Errorf("scanning book: %w", err))
		}
		ret = append(ret, label)
	}

	return ret
}

func withEnv(opts testutils.RunDnoteCmdOptions, env ...string) testutils.RunDnoteCmdOptions {
	return testutils.RunDnoteCmdOptions{Env: append(append([]string{}, opts.Env...), env...)}
}

func TestWorkspaceChoice(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "add", "diva")
	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "add", "rogg")

	get := func(opts testutils.RunDnoteCmdOptions, args ...string) string {
		return testutils.RunDnoteCmd(t, opts, binaryName, append([]string{"config", "get", "workspace"}, args...)...)
	}
	env := withEnv(opts, "DNOTE_WORKSPACE=rogg")

	assert.Equal(t, get(opts), "default (default)\n", "with nothing set")
	assert.Equal(t, get(env), "rogg (env)\n", "with the variable")
	assert.Equal(t, get(env, "--workspace", "default"), "default (flag)\n", "flag over the variable")

	testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "workspace", "diva")
	assert.Equal(t, get(opts), "diva (config)\n", "with the setting")
	assert.Equal(t, get(env), "rogg (env)\n", "variable over the setting")
	assert.Equal(t, get(opts, "--workspace=rogg"), "rogg (flag)\n", "flag over the setting")

	// Each command acts in the chosen workspace only.
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "from-config", "-c", "a")
	testutils.RunDnoteCmd(t, env, binaryName, "add", "from-env", "-c", "b")
	testutils.RunDnoteCmd(t, env, binaryName, "--workspace", "default", "add", "from-flag", "-c", "c")
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "from-flag-after", "-c", "d", "--workspace", "default")

	assert.DeepEqual(t, bookNames(t, testDir, "default"), []string{"from-flag", "from-flag-after"}, "default books")
	assert.DeepEqual(t, bookNames(t, testDir, "diva"), []string{"from-config"}, "diva books")
	assert.DeepEqual(t, bookNames(t, testDir, "rogg"), []string{"from-env"}, "rogg books")

	testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "workspace", "default")
	assert.Equal(t, get(opts), "default (config)\n", "back to default")
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "back", "-c", "e")
	assert.DeepEqual(t, bookNames(t, testDir, "default"), []string{"back", "from-flag", "from-flag-after"}, "default books after going back")
}

func TestWorkspaceIsolation(t *testing.T) {
	_, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "add", "diva")

	testutils.RunDnoteCmd(t, opts, binaryName, "add", "js", "-c", "default note")
	_, stderr, err := runNonInteractive(t, opts, devNull(t), "add", "tasks", "-c", "diva note", "--workspace", "diva")
	assert.Equal(t, err, nil, "adding to diva")
	assert.Equal(t, strings.Contains(stderr, "added to tasks (workspace: diva)"), true, "add should name the workspace")

	_, stderr, err = runNonInteractive(t, opts, devNull(t), "add", "js", "-c", "another")
	assert.Equal(t, err, nil, "adding to default")
	assert.Equal(t, strings.Contains(stderr, "workspace"), false, "add in default should not name a workspace")

	names := func(args ...string) []string {
		var ret []string
		out := testutils.RunDnoteCmd(t, opts, binaryName, append([]string{"view", "--name-only", "--json"}, args...)...)
		testutils.MustUnmarshalJSON(t, []byte(out), &ret)
		return ret
	}
	assert.DeepEqual(t, names(), []string{"js"}, "default books")
	assert.DeepEqual(t, names("--workspace", "diva"), []string{"tasks"}, "diva books")

	out := testutils.RunDnoteCmd(t, opts, binaryName, "find", "note", "--json")
	assert.Equal(t, strings.Contains(out, "default note"), true, "default search finds the default note")
	assert.Equal(t, strings.Contains(out, "diva note"), false, "default search doesn't find the diva note")

	out = testutils.RunDnoteCmd(t, opts, binaryName, "find", "note", "--json", "--workspace", "diva")
	assert.Equal(t, strings.Contains(out, "diva note"), true, "diva search finds the diva note")
	assert.Equal(t, strings.Contains(out, "default note"), false, "diva search doesn't find the default note")

	_, stderr, err = runNonInteractive(t, opts, devNull(t), "remove", "tasks", "-y", "--workspace", "diva")
	assert.Equal(t, err, nil, "removing from diva")
	assert.Equal(t, strings.Contains(stderr, "removed book (workspace: diva)"), true, "remove should name the workspace")
	assert.DeepEqual(t, names(), []string{"js"}, "default books after removing from diva")
}

func TestWorkspaceErrors(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "add", "diva")
	env := withEnv(opts, "DNOTE_WORKSPACE=diva")
	dbPath := filepath.Join(testDir, "custom.db")

	testCases := []struct {
		name     string
		opts     testutils.RunDnoteCmdOptions
		args     []string
		exitCode int
		message  string
	}{
		{"unknown workspace", opts, []string{"view", "--workspace", "nope"}, 1, "dnote workspace add nope"},
		{"unknown workspace in the variable", withEnv(opts, "DNOTE_WORKSPACE=nope"), []string{"add", "js", "-c", "x"}, 1, "dnote workspace add nope"},
		{"invalid name", opts, []string{"view", "--workspace", "Diva"}, 2, "invalid workspace name"},
		{"path in the name", opts, []string{"view", "--workspace", "../x"}, 2, "invalid workspace name"},
		{"dbPath with the flag", opts, []string{"view", "--dbPath", dbPath, "--workspace", "diva"}, 2, "--dbPath can't be used"},
		{"dbPath with the variable", env, []string{"view", "--dbPath", dbPath}, 2, "--dbPath can't be used"},
		{"set workspace with the flag", opts, []string{"config", "set", "workspace", "diva", "--workspace", "diva"}, 2, "--workspace"},
		{"set workspace with the variable", env, []string{"config", "set", "workspace", "default"}, 2, "DNOTE_WORKSPACE"},
		{"set unknown workspace", opts, []string{"config", "set", "workspace", "nope"}, 1, "dnote workspace add nope"},
		{"set invalid workspace", opts, []string{"config", "set", "workspace", "No"}, 2, "invalid workspace name"},
		{"add default", opts, []string{"workspace", "add", "default"}, 2, "always exists"},
		{"add invalid", opts, []string{"workspace", "add", "1x"}, 2, "invalid workspace name"},
		{"add existing", opts, []string{"workspace", "add", "diva"}, 1, "already exists"},
		{"remove default", opts, []string{"workspace", "remove", "default", "-y"}, 2, "can't be removed"},
		{"remove unknown", opts, []string{"workspace", "remove", "nope", "-y"}, 1, "doesn't exist"},
		{"sync all with the variable", env, []string{"sync", "--all"}, 2, "--all can't be used"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, err := runNonInteractive(t, tc.opts, devNull(t), tc.args...)
			assert.Equal(t, exitCodeOf(t, err), tc.exitCode, "exit code mismatch")
			assert.Equal(t, strings.Contains(stderr, tc.message), true, fmt.Sprintf("error should contain %q", tc.message))
		})
	}

	ok, err := utils.FileExists(dbPath)
	assert.Equal(t, err, nil, "checking custom db")
	assert.Equal(t, ok, false, "custom db should not be created")
	ok, err = utils.FileExists(workspaceDBPath(testDir, "nope"))
	assert.Equal(t, err, nil, "checking unknown workspace db")
	assert.Equal(t, ok, false, "unknown workspace should not be created")

	// Commands that manage workspaces work while the chosen one doesn't exist.
	nope := withEnv(opts, "DNOTE_WORKSPACE=nope")
	assert.Equal(t, testutils.RunDnoteCmd(t, nope, binaryName, "config", "get", "workspace"), "nope (env)\n", "config get")
	assert.Equal(t, testutils.RunDnoteCmd(t, nope, binaryName, "workspace", "list"), "  default\n  diva\n", "workspace list")
	testutils.RunDnoteCmd(t, nope, binaryName, "workspace", "add", "nope")
	assert.DeepEqual(t, bookNames(t, testDir, "nope"), []string{}, "added workspace")
}

func TestWorkspaceConfig(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "add", "diva")
	testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "editor", "vim")

	_, stderr, err := runNonInteractive(t, opts, devNull(t), "config", "set", "editor", "nano", "--workspace", "diva")
	assert.Equal(t, err, nil, "setting in diva")
	assert.Equal(t, strings.Contains(stderr, "set editor to nano (workspace: diva)"), true, "set should name the workspace")

	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "editor"), "vim\n", "default editor")
	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "editor", "--workspace", "diva"), "nano\n", "diva editor")
	// Settings that diva doesn't have come from the global config.
	global := testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "apiEndpoint")
	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "apiEndpoint", "--workspace", "diva"), global, "diva apiEndpoint")

	path := filepath.Join(testDir, consts.DnoteDirName, "workspaces", "diva.yaml")
	b, err := os.ReadFile(path)
	assert.Equal(t, err, nil, "reading diva settings")
	assert.Equal(t, string(b), "editor: nano\n", "diva settings")

	// The workspace key in a workspace's settings has no effect.
	if err := os.WriteFile(path, []byte("editor: nano\nworkspace: diva\n"), 0644); err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "workspace", "--workspace", "diva"), "diva (flag)\n", "workspace in diva")
	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "workspace"), "default (default)\n", "workspace in default")

	// The workspace setting always goes to the global config.
	testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "workspace", "diva")
	b, err = os.ReadFile(filepath.Join(testDir, consts.DnoteDirName, consts.ConfigFilename))
	assert.Equal(t, err, nil, "reading global config")
	assert.Equal(t, strings.Contains(string(b), "workspace: diva\n"), true, "global config should have the workspace")
	b, err = os.ReadFile(path)
	assert.Equal(t, err, nil, "reading diva settings")
	assert.Equal(t, string(b), "editor: nano\nworkspace: diva\n", "diva settings should not change")
}

func TestWorkspaceListAndRemove(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "add", "rogg")
	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "add", "diva")
	testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "workspace", "diva")
	testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "editor", "nano")
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "tasks", "-c", "a")

	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "list"), "  default\n* diva\n  rogg\n", "list")

	var got []map[string]any
	testutils.MustUnmarshalJSON(t, []byte(testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "list", "--json")), &got)
	assert.Equal(t, len(got), 3, "list --json count")
	b, _ := json.Marshal(got[1])
	assert.Equal(t, string(b), `{"current":true,"local":true,"name":"diva","server":null}`, "list --json diva")

	_, _, err := runNonInteractive(t, opts, devNull(t), "workspace", "remove", "diva")
	assert.NotEqual(t, err, nil, "remove without -y and without a terminal")
	assert.DeepEqual(t, bookNames(t, testDir, "diva"), []string{"tasks"}, "diva should remain")

	testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "remove", "diva", "-y")

	ok, err := utils.FileExists(filepath.Dir(workspaceDBPath(testDir, "diva")))
	assert.Equal(t, err, nil, "checking diva dir")
	assert.Equal(t, ok, false, "diva files should be removed")
	ok, err = utils.FileExists(filepath.Join(testDir, consts.DnoteDirName, "workspaces", "diva.yaml"))
	assert.Equal(t, err, nil, "checking diva settings")
	assert.Equal(t, ok, false, "diva settings should be removed")

	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "workspace"), "default (config)\n", "setting goes back to default")
	assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "workspace", "list"), "* default\n  rogg\n", "list after remove")
	assert.Equal(t, len(bookNames(t, testDir, "rogg")), 0, "rogg should remain")

	db := database.OpenTestDB(t, testDir)
	var count int
	database.MustScan(t, "counting default books", db.QueryRow("SELECT count(*) FROM books"), &count)
	assert.Equal(t, count, 0, "default should have no books")
}
