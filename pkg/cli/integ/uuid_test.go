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
	"github.com/dnote/dnote/pkg/cli/testutils"
)

type noteJSON struct {
	ID   int    `json:"id"`
	UUID string `json:"uuid"`
	Book string `json:"book"`
	Body string `json:"body"`
}

func TestNoteUUID(t *testing.T) {
	_, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "js", "-c", "first")

	var added noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "add", "js", "-c", "second", "--json"), &added)

	var viewed noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "view", added.UUID, "--json"), &viewed)
	assert.Equal(t, viewed, added, "view by uuid mismatch")

	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "view", strings.ToUpper(added.UUID), "--json"), &viewed)
	assert.Equal(t, viewed.ID, added.ID, "view by uppercase uuid mismatch")

	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "view", "js", added.UUID, "--json"), &viewed)
	assert.Equal(t, viewed.ID, added.ID, "view by book and uuid mismatch")

	var edited noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "edit", added.UUID, "-c", "second edited", "--json"), &edited)
	assert.Equal(t, edited.ID, added.ID, "edited note id mismatch")
	assert.Equal(t, edited.Body, "second edited", "edited body mismatch")

	var removed noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "remove", added.UUID, "-y", "--json"), &removed)
	assert.Equal(t, removed.ID, added.ID, "removed note id mismatch")

	for _, args := range [][]string{
		{"view", added.UUID},
		{"edit", "js", added.UUID, "-c", "again"},
		{"remove", added.UUID, "-y"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			_, _, err := runNonInteractive(t, opts, devNull(t), args...)
			assert.Equal(t, exitCodeOf(t, err), 3, "exit code mismatch")
		})
	}
}

func TestUUIDBookName(t *testing.T) {
	_, opts := setupTestEnv(t)
	bookName := "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b"

	var added noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "add", bookName, "-c", "foo", "--json"), &added)
	assert.Equal(t, added.Book, bookName, "book mismatch")

	var notes []noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "view", bookName, "--json"), &notes)
	assert.Equal(t, len(notes), 1, "note count mismatch")

	// A note uuid takes precedence over a book with the same name.
	testutils.RunDnoteCmd(t, opts, binaryName, "add", added.UUID, "-c", "bar")
	var viewed noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "view", added.UUID, "--json"), &viewed)
	assert.Equal(t, viewed, added, "view should show the note")
}

func TestBookUUID(t *testing.T) {
	_, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "js", "-c", "foo")

	var books []struct {
		UUID  string `json:"uuid"`
		Label string `json:"label"`
	}
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "view", "--json"), &books)
	bookUUID := books[0].UUID

	testutils.RunDnoteCmd(t, opts, binaryName, "edit", bookUUID, "-n", "javascript")

	// The uuid still refers to the book after a rename.
	var notes []noteJSON
	readJSON(t, testutils.RunDnoteCmd(t, opts, binaryName, "view", bookUUID, "--json"), &notes)
	assert.Equal(t, len(notes), 1, "note count mismatch")
	assert.Equal(t, notes[0].Book, "javascript", "book mismatch")

	testutils.RunDnoteCmd(t, opts, binaryName, "remove", bookUUID, "-y")
	_, _, err := runNonInteractive(t, opts, devNull(t), "view", bookUUID)
	assert.Equal(t, exitCodeOf(t, err), 3, "exit code mismatch")
}
