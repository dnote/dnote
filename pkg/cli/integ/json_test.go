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
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/pkg/errors"
)

// readJSON parses dnote --json output, failing the test if it isn't valid.
func readJSON(t *testing.T, stdout string, v interface{}) {
	if err := json.Unmarshal([]byte(stdout), v); err != nil {
		t.Fatal(errors.Wrapf(err, "parsing JSON output:\n%s", stdout))
	}
}

func TestJSONOutput(t *testing.T) {
	_, opts := setupTestEnv(t)

	testutils.RunDnoteCmd(t, opts, binaryName, "add", "linux", "-c", "check disk usage with df")
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "linux", "-c", "list open ports")

	t.Run("view books", func(t *testing.T) {
		var got []map[string]interface{}
		out := testutils.RunDnoteCmd(t, opts, binaryName, "view", "--json")
		assert.Equal(t, json.Unmarshal([]byte(out), &got), nil, "output should be valid JSON")
		assert.Equal(t, len(got), 1, "book count mismatch")
		assert.Equal(t, got[0]["label"], "linux", "book label mismatch")
		assert.Equal(t, got[0]["note_count"], float64(2), "note count mismatch")
	})

	t.Run("view notes in a book", func(t *testing.T) {
		var got []map[string]interface{}
		out := testutils.RunDnoteCmd(t, opts, binaryName, "view", "linux", "--json")
		assert.Equal(t, json.Unmarshal([]byte(out), &got), nil, "output should be valid JSON")
		assert.Equal(t, len(got), 2, "note count mismatch")
		assert.Equal(t, got[1]["body"], "list open ports", "note body mismatch")
	})

	t.Run("view the newest note in a book", func(t *testing.T) {
		var got []map[string]interface{}
		out := testutils.RunDnoteCmd(t, opts, binaryName, "view", "linux", "--sort", "newest", "--limit", "1", "--json")
		readJSON(t, out, &got)
		assert.Equal(t, len(got), 1, "note count mismatch")
		assert.Equal(t, got[0]["body"], "list open ports", "note body mismatch")
	})

	t.Run("view a note", func(t *testing.T) {
		var got map[string]interface{}
		out := testutils.RunDnoteCmd(t, opts, binaryName, "view", "1", "--json")
		assert.Equal(t, json.Unmarshal([]byte(out), &got), nil, "output should be valid JSON")
		assert.Equal(t, got["body"], "check disk usage with df", "note body mismatch")
	})

	t.Run("view book names", func(t *testing.T) {
		var got []string
		out := testutils.RunDnoteCmd(t, opts, binaryName, "view", "--name-only", "--json")
		assert.Equal(t, json.Unmarshal([]byte(out), &got), nil, "output should be valid JSON")
		assert.DeepEqual(t, got, []string{"linux"}, "labels mismatch")
	})

	t.Run("view note content", func(t *testing.T) {
		var got string
		out := testutils.RunDnoteCmd(t, opts, binaryName, "view", "linux", "2", "--content-only", "--json")
		assert.Equal(t, json.Unmarshal([]byte(out), &got), nil, "output should be a JSON string")
		assert.Equal(t, got, "list open ports", "content mismatch")
	})

	t.Run("find", func(t *testing.T) {
		var got []map[string]interface{}
		out := testutils.RunDnoteCmd(t, opts, binaryName, "find", "disk", "--json")
		assert.Equal(t, json.Unmarshal([]byte(out), &got), nil, "output should be valid JSON")
		assert.Equal(t, len(got), 1, "result count mismatch")
		assert.Equal(t, got[0]["book"], "linux", "book mismatch")
		assert.Equal(t, got[0]["snippet"], "check disk usage with df", "snippet mismatch")
	})
}

// add, edit, and remove with --json print the affected note or book in the
// same shape as view --json, and nothing else on stdout.
func TestJSONOutput_writeCommands(t *testing.T) {
	_, opts := setupTestEnv(t)

	type noteJSON struct {
		ID       int     `json:"id"`
		UUID     string  `json:"uuid"`
		Book     string  `json:"book"`
		Body     string  `json:"body"`
		AddedOn  string  `json:"added_on"`
		EditedOn *string `json:"edited_on"`
	}
	type bookJSON struct {
		UUID      string `json:"uuid"`
		Label     string `json:"label"`
		NoteCount int    `json:"note_count"`
	}
	run := func(arg ...string) string {
		stdout, stderr, err := runNonInteractive(t, opts, devNull(t), arg...)
		if err != nil {
			t.Fatal(errors.Wrapf(err, "running dnote %s: %s", strings.Join(arg, " "), stderr))
		}
		return stdout
	}

	// add
	var added noteJSON
	addOut := run("add", "js", "-c", "closures capture variables", "--json")
	readJSON(t, addOut, &added)
	assert.NotEqual(t, added.ID, 0, "added id should be set")
	assert.NotEqual(t, added.UUID, "", "added uuid should be set")
	assert.Equal(t, added.Book, "js", "added book mismatch")
	assert.Equal(t, added.Body, "closures capture variables", "added body mismatch")
	assert.Equal(t, added.EditedOn == nil, true, "new note should have null edited_on")
	assert.Equal(t, addOut, run("view", fmt.Sprint(added.ID), "--json"), "add --json should match view --json")

	// edit note content, then move it to another book
	run("add", "linux", "-c", "df shows disk usage")
	var edited noteJSON
	readJSON(t, run("edit", fmt.Sprint(added.ID), "-c", "closures capture bindings", "--json"), &edited)
	assert.Equal(t, edited.ID, added.ID, "edited id mismatch")
	assert.Equal(t, edited.Body, "closures capture bindings", "edited body mismatch")
	assert.Equal(t, edited.EditedOn != nil, true, "edited note should have edited_on")

	var moved noteJSON
	readJSON(t, run("edit", fmt.Sprint(added.ID), "-b", "linux", "--json"), &moved)
	assert.Equal(t, moved.Book, "linux", "moved book mismatch")

	// edit book name
	var renamed bookJSON
	readJSON(t, run("edit", "linux", "-n", "unix", "--json"), &renamed)
	assert.Equal(t, renamed.Label, "unix", "renamed label mismatch")
	assert.Equal(t, renamed.NoteCount, 2, "renamed note count mismatch")
	assert.NotEqual(t, renamed.UUID, "", "renamed uuid should be set")

	// remove without --yes can't confirm without a terminal: it fails and
	// prints nothing to stdout
	stdout, _, err := runNonInteractive(t, opts, devNull(t), "remove", fmt.Sprint(added.ID), "--json")
	assert.NotEqual(t, err, nil, "remove without --yes should fail without a terminal")
	assert.Equal(t, stdout, "", "failed remove should print nothing to stdout")

	// remove note prints it as it was before removal
	var removed noteJSON
	readJSON(t, run("remove", fmt.Sprint(added.ID), "-y", "--json"), &removed)
	assert.Equal(t, removed.ID, added.ID, "removed id mismatch")
	assert.Equal(t, removed.Body, "closures capture bindings", "removed body mismatch")
	var remaining []noteJSON
	readJSON(t, run("view", "unix", "--json"), &remaining)
	assert.Equal(t, len(remaining), 1, "remaining note count mismatch")

	// remove book
	var removedBook bookJSON
	readJSON(t, run("remove", "unix", "-y", "--json"), &removedBook)
	assert.Equal(t, removedBook.Label, "unix", "removed book label mismatch")
	assert.Equal(t, removedBook.UUID, renamed.UUID, "removed book uuid mismatch")
	assert.Equal(t, removedBook.NoteCount, 1, "removed book note count mismatch")
}
