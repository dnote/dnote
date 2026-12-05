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
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/testutils"
)

// noteFieldsJSON is a note in JSON output, with its fields.
type noteFieldsJSON struct {
	ID     int            `json:"id"`
	Body   string         `json:"body"`
	Fields map[string]any `json:"fields"`
}

// runFails runs a dnote command that should fail and returns its stderr.
func runFails(t *testing.T, opts testutils.RunDnoteCmdOptions, arg ...string) string {
	t.Helper()

	cmd, stderr, stdout, err := testutils.NewDnoteCmd(opts, binaryName, arg...)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(); err == nil {
		t.Fatalf("dnote %s succeeded, want an error. stdout:\n%s", strings.Join(arg, " "), stdout)
	}

	return stderr.String() + stdout.String()
}

func ids(notes []noteFieldsJSON) []int {
	ret := []int{}
	for _, n := range notes {
		ret = append(ret, n.ID)
	}

	return ret
}

func TestFields(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	run := func(arg ...string) string {
		t.Helper()
		return testutils.RunDnoteCmd(t, opts, binaryName, arg...)
	}
	note := func(id string) noteFieldsJSON {
		t.Helper()
		var n noteFieldsJSON
		readJSON(t, run("view", id, "--json"), &n)
		return n
	}

	// 1: a task with fields, 2: another, 3: no fields, 4: in another book
	var added noteFieldsJSON
	readJSON(t, run("add", "tasks", "-c", "fix the peer loop", "--set", "status=inbox", "--set", "priority=p1",
		"--add", "tags=bgp", "--add", "tags=fsm", "--json"), &added)
	assert.DeepEqual(t, added.Fields, map[string]any{"status": "inbox", "priority": "p1", "tags": []any{"bgp", "fsm"}}, "added fields")
	run("add", "tasks", "-c", "write docs", "--set", "status=ready", "--add", "tags=docs")
	run("add", "tasks", "-c", "plain note")
	run("add", "ideas", "-c", "an idea", "--set", "status=ready")

	t.Run("edit changes fields and marks the note dirty", func(t *testing.T) {
		db := database.OpenTestDB(t, testDir)
		database.MustExec(t, "clearing dirty", db, "UPDATE notes SET dirty = false")

		var n noteFieldsJSON
		readJSON(t, run("edit", "1", "--set", "status=ready", "--unset", "priority", "--remove", "tags=fsm", "--add", "tags=rib", "--json"), &n)
		assert.DeepEqual(t, n.Fields, map[string]any{"status": "ready", "tags": []any{"bgp", "rib"}}, "edited fields")
		assert.Equal(t, n.Body, "fix the peer loop", "body should not change")

		var dirty bool
		database.MustScan(t, "dirty", db.QueryRow("SELECT dirty FROM notes WHERE rowid = 1"), &dirty)
		assert.Equal(t, dirty, true, "edited note should be dirty")
	})

	t.Run("an edit that changes nothing writes nothing", func(t *testing.T) {
		db := database.OpenTestDB(t, testDir)
		database.MustExec(t, "clearing dirty", db, "UPDATE notes SET dirty = false")

		run("edit", "2", "--set", "status=ready")

		var dirty bool
		database.MustScan(t, "dirty", db.QueryRow("SELECT dirty FROM notes WHERE rowid = 2"), &dirty)
		assert.Equal(t, dirty, false, "unchanged note should not be dirty")
	})

	t.Run("fields and content in one edit", func(t *testing.T) {
		var n noteFieldsJSON
		readJSON(t, run("edit", "3", "-c", "plain note, edited", "--set", "owner=me", "--json"), &n)
		assert.Equal(t, n.Body, "plain note, edited", "body")
		assert.DeepEqual(t, n.Fields, map[string]any{"owner": "me"}, "fields")

		var unset noteFieldsJSON
		readJSON(t, run("edit", "3", "--unset", "owner", "--json"), &unset)
		assert.DeepEqual(t, unset.Fields, map[string]any{}, "fields after unset")
		assert.Equal(t, unset.Body, "plain note, edited", "body after unset")
	})

	t.Run("invalid changes are refused and change nothing", func(t *testing.T) {
		before := note("1")

		cases := [][]string{
			{"edit", "1", "--add", "status=x"},                       // status holds a string
			{"edit", "1", "--set", "a=1", "--unset", "a"},            // both set and unset
			{"edit", "1", "--set", "a=1", "--set", "a=2"},            // set twice
			{"edit", "1", "--set", "Bad=1"},                          // invalid key
			{"edit", "1", "--set", "novalue"},                        // not key=value
			{"edit", "1", "--set", "a=" + strings.Repeat("x", 1025)}, // too long
			{"edit", "tasks", "--set", "a=b"},                        // a book has no fields
			{"add", "tasks", "-c", "x", "--set", "Bad=1"},            // invalid key on add
		}
		for _, args := range cases {
			runFails(t, opts, args...)
		}

		assert.DeepEqual(t, note("1"), before, "note 1 should not change")

		var count int
		db := database.OpenTestDB(t, testDir)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &count)
		assert.Equal(t, count, 4, "a refused add should not add a note")
	})

	t.Run("view --where", func(t *testing.T) {
		cases := []struct {
			where []string
			want  []int
		}{
			{[]string{"status=ready"}, []int{1, 2}},
			{[]string{"tags=bgp"}, []int{1}},
			{[]string{"status=ready", "tags=docs"}, []int{2}},
			{[]string{"status!=ready"}, []int{3}},
			{[]string{"tags"}, []int{1, 2}},
			{[]string{"status=done"}, []int{}},
		}
		for _, tc := range cases {
			args := []string{"view", "tasks", "--json"}
			for _, w := range tc.where {
				args = append(args, "--where", w)
			}

			var got []noteFieldsJSON
			readJSON(t, run(args...), &got)
			assert.DeepEqual(t, ids(got), tc.want, strings.Join(tc.where, " "))
		}

		out := run("view", "tasks", "--where", "status=ready")
		assert.Equal(t, strings.Contains(out, "write docs") && !strings.Contains(out, "plain note"), true, "text output should be filtered")

		runFails(t, opts, "view", "--where", "status=ready")
		runFails(t, opts, "view", "tasks", "--where", "Bad")
	})

	t.Run("find --where", func(t *testing.T) {
		find := func(args ...string) []int {
			t.Helper()
			var got []noteFieldsJSON
			readJSON(t, run(append([]string{"find", "--json"}, args...)...), &got)
			return ids(got)
		}

		assert.DeepEqual(t, find("--where", "status=ready"), []int{4, 2, 1}, "all books, newest first")
		assert.DeepEqual(t, find("--where", "status=ready", "-b", "tasks", "--sort", "oldest", "--limit", "1"), []int{1}, "one book, oldest, limit")
		assert.DeepEqual(t, find("docs", "--where", "status=ready"), []int{2}, "keywords and fields")
		assert.DeepEqual(t, find("docs", "--where", "tags=bgp"), []int{}, "keywords and fields not matching")
		// find matches the body, not field values
		assert.DeepEqual(t, find("bgp"), []int{}, "field values are not searched")

		runFails(t, opts, "find")
	})

	t.Run("view --fields", func(t *testing.T) {
		var all map[string]map[string]int
		readJSON(t, run("view", "--fields", "--json"), &all)
		assert.DeepEqual(t, all, map[string]map[string]int{
			"status": {"ready": 3},
			"tags":   {"bgp": 1, "rib": 1, "docs": 1},
		}, "all books")

		var book map[string]map[string]int
		readJSON(t, run("view", "tasks", "--fields", "--where", "tags=docs", "--json"), &book)
		assert.DeepEqual(t, book, map[string]map[string]int{
			"status": {"ready": 1},
			"tags":   {"docs": 1},
		}, "one book with a condition")

		out := run("view", "--fields")
		assert.Equal(t, strings.Contains(out, "status: ready (3)"), true, "text output: "+out)

		runFails(t, opts, "view", "1", "--fields")
		runFails(t, opts, "view", "--fields", "--limit", "1")
	})

	t.Run("text output shows fields", func(t *testing.T) {
		out := run("view", "1")
		assert.Equal(t, strings.Contains(out, "fields: status: ready · tags: bgp, rib"), true, "note text output: "+out)
	})

	t.Run("deleted notes are not listed", func(t *testing.T) {
		run("remove", "2", "-y")

		var got []noteFieldsJSON
		readJSON(t, run("find", "--where", "tags=docs", "--json"), &got)
		assert.DeepEqual(t, ids(got), []int{}, "deleted note")

		var all map[string]map[string]int
		readJSON(t, run("view", "--fields", "--json"), &all)
		assert.Equal(t, all["tags"]["docs"], 0, "deleted note's value should not be counted")
	})
}
