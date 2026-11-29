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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/testutils"
)

// runNonInteractive runs dnote with stdin connected to the given file instead
// of a terminal. It fails the test if the
// command doesn't exit within 10 seconds, for example because it is waiting for
// a prompt answer or an editor that nobody can see.
func runNonInteractive(t *testing.T, opts testutils.RunDnoteCmdOptions, stdin *os.File, arg ...string) (string, string, error) {
	t.Logf("running: %s %s", binaryName, strings.Join(arg, " "))

	cmd, stderr, stdout, err := testutils.NewDnoteCmd(opts, binaryName, arg...)
	if err != nil {
		t.Fatal(fmt.Errorf("getting command: %w", err))
	}
	cmd.Stdin = stdin

	if err := cmd.Start(); err != nil {
		t.Fatal(fmt.Errorf("starting command: %w", err))
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		t.Logf("\n%s%s", stdout.String(), stderr.String())
		return stdout.String(), stderr.String(), err
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatalf("dnote %s blocked waiting for input. output:\n%s%s", strings.Join(arg, " "), stdout.String(), stderr.String())
		return "", "", nil
	}
}

// devNull returns /dev/null opened for reading: not a terminal, and nothing
// to read.
func devNull(t *testing.T) *os.File {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(fmt.Errorf("opening dev null: %w", err))
	}
	t.Cleanup(func() { f.Close() })

	return f
}

// pipeWith returns the read end of a pipe containing content, already closed
// for writing, like `echo content | dnote ...`.
func pipeWith(t *testing.T, content string) *os.File {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(fmt.Errorf("creating pipe: %w", err))
	}
	if _, err := w.WriteString(content); err != nil {
		t.Fatal(fmt.Errorf("writing to pipe: %w", err))
	}
	w.Close()
	t.Cleanup(func() { r.Close() })

	return r
}

// useStuckEditor configures an editor that never exits, like a real editor
// that nobody can see or close. If dnote opened it, runNonInteractive would
// time out.
func useStuckEditor(t *testing.T, testDir string) {
	dir := filepath.Join(testDir, consts.DnoteDirName)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(fmt.Errorf("creating dnote dir: %w", err))
	}
	editor := filepath.Join(testDir, "stuck-editor")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\nsleep 30\n"), 0755); err != nil {
		t.Fatal(fmt.Errorf("writing editor script: %w", err))
	}
	cfg := fmt.Sprintf("editor: %s\napiEndpoint: http://127.0.0.1:0/api\nenableUpgradeCheck: false\n", editor)
	if err := os.WriteFile(filepath.Join(dir, consts.ConfigFilename), []byte(cfg), 0644); err != nil {
		t.Fatal(fmt.Errorf("writing config: %w", err))
	}
}

func TestUpgradeCheck_defaultOff(t *testing.T) {
	testDir, opts := setupTestEnv(t)

	testutils.RunDnoteCmd(t, opts, binaryName, "view")

	cfg, err := os.ReadFile(filepath.Join(testDir, consts.DnoteDirName, consts.ConfigFilename))
	if err != nil {
		t.Fatal(fmt.Errorf("reading config: %w", err))
	}
	assert.Equal(t, strings.Contains(string(cfg), "enableUpgradeCheck: false"), true,
		fmt.Sprintf("new config should disable upgrade check. got:\n%s", cfg))
}

// Running dnote with an open, silent stdin pipe must not be blocked by the
// upgrade prompt, even when the check is enabled and due.
func TestUpgradeCheck_nonInteractiveDoesNotBlock(t *testing.T) {
	testDir, opts := setupTestEnv(t)

	// Initialize, then enable the upgrade check and make it due.
	testutils.RunDnoteCmd(t, opts, binaryName, "view")

	cfgPath := filepath.Join(testDir, consts.DnoteDirName, consts.ConfigFilename)
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(fmt.Errorf("reading config: %w", err))
	}
	cfg = []byte(strings.Replace(string(cfg), "enableUpgradeCheck: false", "enableUpgradeCheck: true", 1))
	if err := os.WriteFile(cfgPath, cfg, 0644); err != nil {
		t.Fatal(fmt.Errorf("writing config: %w", err))
	}

	db := database.OpenTestDB(t, testDir)
	database.MustExec(t, "making upgrade check due", db,
		"UPDATE system SET value = ? WHERE key = ?", 1, consts.SystemLastUpgrade)

	// Execute with a stdin pipe that is never written to or closed.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(fmt.Errorf("creating pipe: %w", err))
	}
	defer r.Close()
	defer w.Close()

	stdout, stderr, err := runNonInteractive(t, opts, r, "add", "js", "-c", "foo")
	output := stdout + stderr
	if err != nil {
		t.Fatal(fmt.Errorf("running add: %w", err))
	}

	// Test
	assert.Equal(t, strings.Contains(output, "check for upgrade?"), false,
		fmt.Sprintf("should not prompt. output:\n%s", output))

	var lastUpgrade int64
	database.MustScan(t, "scanning last upgrade",
		db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemLastUpgrade), &lastUpgrade)
	assert.Equal(t, lastUpgrade, int64(1), "last upgrade should not be touched")

	var noteCount int
	database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)
	assert.Equal(t, noteCount, 1, "note should be added")
}

// Without a terminal, add and edit must never open an editor. They read piped
// input, or fail fast when there is none.
func TestHeadless_noEditor(t *testing.T) {
	t.Run("add with no input fails fast", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)
		useStuckEditor(t, testDir)

		stdout, stderr, err := runNonInteractive(t, opts, devNull(t), "add", "js")
		output := stdout + stderr
		assert.NotEqual(t, err, nil, "add without content should fail")
		assert.Equal(t, strings.Contains(output, "pass the content with -c or pipe it in"), true,
			fmt.Sprintf("error should explain how to pass content. output:\n%s", output))

		db := database.OpenTestDB(t, testDir)
		var noteCount int
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)
		assert.Equal(t, noteCount, 0, "no note should be added")
	})

	t.Run("edit note reads piped content", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)
		useStuckEditor(t, testDir)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		_, _, err := runNonInteractive(t, opts, pipeWith(t, "n2 body from pipe\n"), "--dbPath", dbPath, "edit", "2")
		if err != nil {
			t.Fatal(fmt.Errorf("running edit: %w", err))
		}

		var body string
		database.MustScan(t, "getting note body", db.QueryRow("SELECT body FROM notes WHERE rowid = ?", 2), &body)
		assert.Equal(t, body, "n2 body from pipe", "note body mismatch")
	})

	t.Run("edit note with no input fails fast", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)
		useStuckEditor(t, testDir)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		var before string
		database.MustScan(t, "getting note body", db.QueryRow("SELECT body FROM notes WHERE rowid = ?", 2), &before)

		stdout, stderr, err := runNonInteractive(t, opts, devNull(t), "--dbPath", dbPath, "edit", "2")
		output := stdout + stderr
		assert.NotEqual(t, err, nil, "edit without content should fail")
		assert.Equal(t, strings.Contains(output, "pass the content with -c or pipe it in"), true,
			fmt.Sprintf("error should explain how to pass content. output:\n%s", output))

		var after string
		database.MustScan(t, "getting note body", db.QueryRow("SELECT body FROM notes WHERE rowid = ?", 2), &after)
		assert.Equal(t, after, before, "note should be unchanged")
	})

	t.Run("edit book reads piped name", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)
		useStuckEditor(t, testDir)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup1(t, db)

		_, _, err := runNonInteractive(t, opts, pipeWith(t, "js-edited\n"), "--dbPath", dbPath, "edit", "js")
		if err != nil {
			t.Fatal(fmt.Errorf("running edit: %w", err))
		}

		var count int
		database.MustScan(t, "counting renamed book", db.QueryRow("SELECT count(*) FROM books WHERE label = ?", "js-edited"), &count)
		assert.Equal(t, count, 1, "book should be renamed")
	})

	t.Run("edit book with no input fails fast", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)
		useStuckEditor(t, testDir)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup1(t, db)

		stdout, stderr, err := runNonInteractive(t, opts, devNull(t), "--dbPath", dbPath, "edit", "js")
		output := stdout + stderr
		assert.NotEqual(t, err, nil, "edit book without a name should fail")
		assert.Equal(t, strings.Contains(output, "pass the new name with -n or pipe it in"), true,
			fmt.Sprintf("error should explain how to pass the name. output:\n%s", output))

		var count int
		database.MustScan(t, "counting book", db.QueryRow("SELECT count(*) FROM books WHERE label = ?", "js"), &count)
		assert.Equal(t, count, 1, "book should be unchanged")
	})
}

// Without a terminal and without -y, remove gets no answer to its
// confirmation. It must fail with a hint and leave the data as it was.
func TestHeadless_confirm(t *testing.T) {
	testCases := []struct {
		target string
		query  string
	}{
		{"1", "SELECT count(*) FROM notes WHERE deleted = false"},
		{"js", "SELECT count(*) FROM books WHERE deleted = false"},
	}

	for _, tc := range testCases {
		t.Run("remove "+tc.target, func(t *testing.T) {
			_, opts := setupTestEnv(t)
			db, dbPath := database.InitTestFileDB(t)
			testutils.Setup2(t, db)

			var before int
			database.MustScan(t, "counting before", db.QueryRow(tc.query), &before)

			stdout, stderr, err := runNonInteractive(t, opts, devNull(t), "--dbPath", dbPath, "remove", tc.target)
			assert.Equal(t, exitCodeOf(t, err), 1, "exit code mismatch")
			assert.Equal(t, strings.Contains(stdout+stderr, "pass -y to remove without confirming"), true,
				fmt.Sprintf("error should suggest -y. output:\n%s%s", stdout, stderr))

			var after int
			database.MustScan(t, "counting after", db.QueryRow(tc.query), &after)
			assert.Equal(t, after, before, "nothing should be removed")
		})
	}
}

// Without a terminal, login must not prompt. It fails fast with a hint about
// the flags to use instead.
func TestHeadless_login(t *testing.T) {
	testCases := []struct {
		args     []string
		stdin    string
		exitCode int
		message  string
	}{
		{[]string{"login"}, "", 1, "pass the email with -u and the password with --password-stdin"},
		{[]string{"login", "-u", "alice@example.com"}, "", 1, "pass the password with --password-stdin"},
		{[]string{"login", "-u", "alice@example.com", "--password-stdin"}, "", 1, "Password is empty"},
		{[]string{"login", "-u", "alice@example.com", "--password-stdin"}, "\n", 1, "Password is empty"},
		{[]string{"login", "--password-stdin"}, "pass1234\n", 2, "--password-stdin requires --username"},
		{[]string{"login", "-u", "alice@example.com", "-p", "pass1234", "--password-stdin"}, "pass1234\n", 2, "can't be used together"},
	}

	for _, tc := range testCases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, opts := setupTestEnv(t)

			stdout, stderr, err := runNonInteractive(t, opts, pipeWith(t, tc.stdin), tc.args...)
			assert.Equal(t, exitCodeOf(t, err), tc.exitCode, "exit code mismatch")
			assert.Equal(t, strings.Contains(stdout+stderr, tc.message), true,
				fmt.Sprintf("output should contain %q. output:\n%s%s", tc.message, stdout, stderr))
		})
	}
}

// TestHeadless_session runs several commands in a row against the same
// notes, none of them in a terminal, with an editor that would never exit and
// an upgrade check that is enabled and due. Every step must finish without waiting for input.
func TestHeadless_session(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	useStuckEditor(t, testDir)

	// Enable the upgrade check, and make it due once the database exists.
	cfgPath := filepath.Join(testDir, consts.DnoteDirName, consts.ConfigFilename)
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(fmt.Errorf("reading config: %w", err))
	}
	cfg = []byte(strings.Replace(string(cfg), "enableUpgradeCheck: false", "enableUpgradeCheck: true", 1))
	if err := os.WriteFile(cfgPath, cfg, 0644); err != nil {
		t.Fatal(fmt.Errorf("writing config: %w", err))
	}
	if _, _, err := runNonInteractive(t, opts, devNull(t), "view"); err != nil {
		t.Fatal(fmt.Errorf("initializing: %w", err))
	}
	db := database.OpenTestDB(t, testDir)
	database.MustExec(t, "making upgrade check due", db,
		"UPDATE system SET value = ? WHERE key = ?", 1, consts.SystemLastUpgrade)

	// An open stdin pipe that never sends anything.
	silentIn, silentInWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(fmt.Errorf("creating pipe: %w", err))
	}
	defer silentIn.Close()
	defer silentInWriter.Close()

	var allOutput strings.Builder
	run := func(stdin *os.File, arg ...string) string {
		stdout, stderr, err := runNonInteractive(t, opts, stdin, arg...)
		allOutput.WriteString(stdout + stderr)
		if err != nil {
			t.Fatal(fmt.Errorf("running dnote %s: %s: %w", strings.Join(arg, " "), stderr, err))
		}
		return stdout
	}

	// 1. Add notes with -c and with piped content.
	run(silentIn, "add", "js", "-c", "closures capture variables")
	run(pipeWith(t, "promises are eager\nobservables are lazy\n"), "add", "js")

	// 2. Read them back as JSON and find the piped note.
	var notes []struct {
		ID   int    `json:"id"`
		Body string `json:"body"`
	}
	readJSON(t, run(devNull(t), "view", "js", "--json"), &notes)
	assert.Equal(t, len(notes), 2, "note count mismatch")
	pipedID := 0
	for _, n := range notes {
		if n.Body == "promises are eager\nobservables are lazy" {
			pipedID = n.ID
		}
	}
	assert.NotEqual(t, pipedID, 0, fmt.Sprintf("piped note not found in %+v", notes))

	// 3. Edit that note by piping new content, then find it.
	run(pipeWith(t, "promises run immediately\n"), "edit", fmt.Sprint(pipedID))
	var found []struct {
		ID   int    `json:"id"`
		Body string `json:"body"`
	}
	readJSON(t, run(devNull(t), "find", "immediately", "--json"), &found)
	assert.Equal(t, len(found), 1, "find result count mismatch")
	assert.Equal(t, found[0].ID, pipedID, "found note id mismatch")
	assert.Equal(t, found[0].Body, "promises run immediately", "edited body mismatch")

	// 4. Rename the book by piping the new name.
	run(pipeWith(t, "javascript\n"), "edit", "js")
	var books []string
	readJSON(t, run(devNull(t), "view", "--name-only", "--json"), &books)
	assert.DeepEqual(t, books, []string{"javascript"}, "book names mismatch")

	// 5. A command missing its content fails fast with a hint, instead of
	// opening the editor.
	stdout, stderr, err := runNonInteractive(t, opts, devNull(t), "add", "javascript")
	allOutput.WriteString(stdout + stderr)
	assert.NotEqual(t, err, nil, "add without content should fail")
	assert.Equal(t, strings.Contains(stdout+stderr, "pass the content with -c or pipe it in"), true,
		fmt.Sprintf("error should explain how to pass content. output:\n%s%s", stdout, stderr))

	// The session never prompted, and the upgrade check stayed untouched.
	assert.Equal(t, strings.Contains(allOutput.String(), "check for upgrade?"), false,
		fmt.Sprintf("session should never prompt. output:\n%s", allOutput.String()))
	var lastUpgrade int64
	database.MustScan(t, "scanning last upgrade",
		db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemLastUpgrade), &lastUpgrade)
	assert.Equal(t, lastUpgrade, int64(1), "last upgrade should not be touched")
}

// stdout carries only command output, so it can be parsed.
// Messages such as successes and errors go to stderr.
func TestOutputStreams(t *testing.T) {
	t.Run("success message goes to stderr, note details to stdout", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		stdout, stderr, err := runNonInteractive(t, opts, devNull(t), "add", "js", "-c", "foo")
		if err != nil {
			t.Fatal(fmt.Errorf("running add: %w", err))
		}

		assert.Equal(t, strings.Contains(stderr, "added to js"), true, fmt.Sprintf("stderr should have the success message. got:\n%s", stderr))
		assert.Equal(t, strings.Contains(stdout, "added to js"), false, fmt.Sprintf("stdout should not have the success message. got:\n%s", stdout))
		assert.Equal(t, strings.Contains(stdout, "note id: 1"), true, fmt.Sprintf("stdout should have the note details. got:\n%s", stdout))
	})

	t.Run("error goes to stderr, nothing to stdout", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		stdout, stderr, err := runNonInteractive(t, opts, devNull(t), "edit", "999", "-c", "foo")
		assert.NotEqual(t, err, nil, "editing a missing note should fail")
		assert.Equal(t, strings.Contains(stderr, "note 999 not found"), true, fmt.Sprintf("stderr should have the error. got:\n%s", stderr))
		assert.Equal(t, stdout, "", "stdout should be empty")
	})

	t.Run("json output is the only thing on stdout", func(t *testing.T) {
		_, opts := setupTestEnv(t)
		if _, _, err := runNonInteractive(t, opts, devNull(t), "add", "js", "-c", "foo"); err != nil {
			t.Fatal(fmt.Errorf("running add: %w", err))
		}

		for _, args := range [][]string{{"view", "--json"}, {"view", "js", "--json"}, {"view", "1", "--json"}, {"find", "foo", "--json"}} {
			stdout, _, err := runNonInteractive(t, opts, devNull(t), args...)
			if err != nil {
				t.Fatal(fmt.Errorf("running %s: %w", strings.Join(args, " "), err))
			}
			var v interface{}
			readJSON(t, stdout, &v)
		}
	})
}
