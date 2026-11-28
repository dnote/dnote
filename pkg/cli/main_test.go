/* Copyright 2025 Dnote Authors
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

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/pkg/errors"
)

var binaryName = "test-dnote"

// setupTestEnv creates a unique test directory for parallel test execution
func setupTestEnv(t *testing.T) (string, testutils.RunDnoteCmdOptions) {
	testDir := t.TempDir()
	opts := testutils.RunDnoteCmdOptions{
		Env: []string{
			fmt.Sprintf("XDG_CONFIG_HOME=%s", testDir),
			fmt.Sprintf("XDG_DATA_HOME=%s", testDir),
			fmt.Sprintf("XDG_CACHE_HOME=%s", testDir),
		},
	}
	return testDir, opts
}

func TestMain(m *testing.M) {
	if err := exec.Command("go", "build", "--tags", "fts5", "-o", binaryName).Run(); err != nil {
		log.Print(errors.Wrap(err, "building a binary").Error())
		os.Exit(1)
	}

	os.Exit(m.Run())
}

func TestInit(t *testing.T) {
	testDir, opts := setupTestEnv(t)

	// Execute
	// run an arbitrary command "view" due to https://github.com/spf13/cobra/issues/1056
	testutils.RunDnoteCmd(t, opts, binaryName, "view")

	db := database.OpenTestDB(t, testDir)

	// Test
	ok, err := utils.FileExists(testDir)
	if err != nil {
		t.Fatal(errors.Wrap(err, "checking if dnote dir exists"))
	}
	if !ok {
		t.Errorf("dnote directory was not initialized")
	}

	ok, err = utils.FileExists(fmt.Sprintf("%s/%s/%s", testDir, consts.DnoteDirName, consts.ConfigFilename))
	if err != nil {
		t.Fatal(errors.Wrap(err, "checking if dnote config exists"))
	}
	if !ok {
		t.Errorf("config file was not initialized")
	}

	var notesTableCount, booksTableCount, systemTableCount int
	database.MustScan(t, "counting notes",
		db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = ? AND name = ?", "table", "notes"), &notesTableCount)
	database.MustScan(t, "counting books",
		db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = ? AND name = ?", "table", "books"), &booksTableCount)
	database.MustScan(t, "counting system",
		db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = ? AND name = ?", "table", "system"), &systemTableCount)

	assert.Equal(t, notesTableCount, 1, "notes table count mismatch")
	assert.Equal(t, booksTableCount, 1, "books table count mismatch")
	assert.Equal(t, systemTableCount, 1, "system table count mismatch")

	// test that all default system configurations are generated
	var lastUpgrade, lastMaxUSN, lastSyncAt string
	database.MustScan(t, "scanning last upgrade",
		db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemLastUpgrade), &lastUpgrade)
	database.MustScan(t, "scanning last max usn",
		db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemLastMaxUSN), &lastMaxUSN)
	database.MustScan(t, "scanning last sync at",
		db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemLastSyncAt), &lastSyncAt)

	assert.NotEqual(t, lastUpgrade, "", "last upgrade should not be empty")
	assert.NotEqual(t, lastMaxUSN, "", "last max usn should not be empty")
	assert.NotEqual(t, lastSyncAt, "", "last sync at should not be empty")
}

func TestAddNote(t *testing.T) {
	t.Run("new book", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)

		// Set up and execute
		testutils.RunDnoteCmd(t, opts, binaryName, "add", "js", "-c", "foo")
		testutils.MustWaitDnoteCmd(t, opts, testutils.UserContent, binaryName, "add", "js")

		db := database.OpenTestDB(t, testDir)

		// Test
		var noteCount, bookCount int
		database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)

		assert.Equalf(t, bookCount, 1, "book count mismatch")
		assert.Equalf(t, noteCount, 2, "note count mismatch")

		var book database.Book
		database.MustScan(t, "getting book", db.QueryRow("SELECT uuid, dirty FROM books where label = ?", "js"), &book.UUID, &book.Dirty)
		var note database.Note
		database.MustScan(t, "getting note",
			db.QueryRow("SELECT uuid, body, added_on, dirty FROM notes where book_uuid = ?", book.UUID), &note.UUID, &note.Body, &note.AddedOn, &note.Dirty)

		assert.Equal(t, book.Dirty, true, "Book dirty mismatch")

		assert.NotEqual(t, note.UUID, "", "Note should have UUID")
		assert.Equal(t, note.Body, "foo", "Note body mismatch")
		assert.Equal(t, note.Dirty, true, "Note dirty mismatch")
		assert.NotEqual(t, note.AddedOn, int64(0), "Note added_on mismatch")
	})

	t.Run("existing book", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		// Setup
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup3(t, db)

		// Execute
		testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "add", "js", "-c", "foo")

		// Test

		var noteCount, bookCount int
		database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)

		assert.Equalf(t, bookCount, 1, "book count mismatch")
		assert.Equalf(t, noteCount, 2, "note count mismatch")

		var n1, n2 database.Note
		database.MustScan(t, "getting n1",
			db.QueryRow("SELECT uuid, body, added_on, dirty FROM notes WHERE book_uuid = ? AND uuid = ?", "js-book-uuid", "43827b9a-c2b0-4c06-a290-97991c896653"), &n1.UUID, &n1.Body, &n1.AddedOn, &n1.Dirty)
		database.MustScan(t, "getting n2",
			db.QueryRow("SELECT uuid, body, added_on, dirty FROM notes WHERE book_uuid = ? AND body = ?", "js-book-uuid", "foo"), &n2.UUID, &n2.Body, &n2.AddedOn, &n2.Dirty)

		var book database.Book
		database.MustScan(t, "getting book", db.QueryRow("SELECT dirty FROM books where label = ?", "js"), &book.Dirty)

		assert.Equal(t, book.Dirty, false, "Book dirty mismatch")

		assert.NotEqual(t, n1.UUID, "", "n1 should have UUID")
		assert.Equal(t, n1.Body, "Booleans have toString()", "n1 body mismatch")
		assert.Equal(t, n1.AddedOn, int64(1515199943), "n1 added_on mismatch")
		assert.Equal(t, n1.Dirty, false, "n1 dirty mismatch")

		assert.NotEqual(t, n2.UUID, "", "n2 should have UUID")
		assert.Equal(t, n2.Body, "foo", "n2 body mismatch")
		assert.Equal(t, n2.Dirty, true, "n2 dirty mismatch")
	})
}

func TestEditNote(t *testing.T) {
	t.Run("content flag", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		// Setup
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		// Execute
		testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "edit", "2", "-c", "foo bar")

		// Test
		var noteCount, bookCount int
		database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)

		assert.Equalf(t, bookCount, 1, "book count mismatch")
		assert.Equalf(t, noteCount, 2, "note count mismatch")

		var n1, n2 database.Note
		database.MustScan(t, "getting n1",
			db.QueryRow("SELECT uuid, body, added_on, dirty FROM notes where book_uuid = ? AND uuid = ?", "js-book-uuid", "43827b9a-c2b0-4c06-a290-97991c896653"), &n1.UUID, &n1.Body, &n1.AddedOn, &n1.Dirty)
		database.MustScan(t, "getting n2",
			db.QueryRow("SELECT uuid, body, added_on, dirty FROM notes where book_uuid = ? AND uuid = ?", "js-book-uuid", "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f"), &n2.UUID, &n2.Body, &n2.AddedOn, &n2.Dirty)

		assert.Equal(t, n1.UUID, "43827b9a-c2b0-4c06-a290-97991c896653", "n1 should have UUID")
		assert.Equal(t, n1.Body, "Booleans have toString()", "n1 body mismatch")
		assert.Equal(t, n1.Dirty, false, "n1 dirty mismatch")

		assert.Equal(t, n2.UUID, "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f", "Note should have UUID")
		assert.Equal(t, n2.Body, "foo bar", "Note body mismatch")
		assert.Equal(t, n2.Dirty, true, "n2 dirty mismatch")
		assert.NotEqual(t, n2.EditedOn, 0, "Note edited_on mismatch")
	})

	t.Run("book flag", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		// Setup
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup5(t, db)

		// Execute
		testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "edit", "2", "-b", "linux")

		// Test
		var noteCount, bookCount int
		database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)

		assert.Equalf(t, bookCount, 2, "book count mismatch")
		assert.Equalf(t, noteCount, 2, "note count mismatch")

		var n1, n2 database.Note
		database.MustScan(t, "getting n1",
			db.QueryRow("SELECT uuid, book_uuid, body, added_on, dirty FROM notes where uuid = ?", "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f"), &n1.UUID, &n1.BookUUID, &n1.Body, &n1.AddedOn, &n1.Dirty)
		database.MustScan(t, "getting n2",
			db.QueryRow("SELECT uuid, book_uuid, body, added_on, dirty FROM notes where uuid = ?", "43827b9a-c2b0-4c06-a290-97991c896653"), &n2.UUID, &n2.BookUUID, &n2.Body, &n2.AddedOn, &n2.Dirty)

		assert.Equal(t, n1.BookUUID, "js-book-uuid", "n1 BookUUID mismatch")
		assert.Equal(t, n1.Body, "n1 body", "n1 Body mismatch")
		assert.Equal(t, n1.Dirty, false, "n1 Dirty mismatch")
		assert.Equal(t, n1.EditedOn, int64(0), "n1 EditedOn mismatch")

		assert.Equal(t, n2.BookUUID, "linux-book-uuid", "n2 BookUUID mismatch")
		assert.Equal(t, n2.Body, "n2 body", "n2 Body mismatch")
		assert.Equal(t, n2.Dirty, true, "n2 Dirty mismatch")
		assert.NotEqual(t, n2.EditedOn, 0, "n2 EditedOn mismatch")
	})

	t.Run("book flag and content flag", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		// Setup
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup5(t, db)

		// Execute
		testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "edit", "2", "-b", "linux", "-c", "n2 body updated")

		// Test
		var noteCount, bookCount int
		database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)

		assert.Equalf(t, bookCount, 2, "book count mismatch")
		assert.Equalf(t, noteCount, 2, "note count mismatch")

		var n1, n2 database.Note
		database.MustScan(t, "getting n1",
			db.QueryRow("SELECT uuid, book_uuid, body, added_on, dirty FROM notes where uuid = ?", "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f"), &n1.UUID, &n1.BookUUID, &n1.Body, &n1.AddedOn, &n1.Dirty)
		database.MustScan(t, "getting n2",
			db.QueryRow("SELECT uuid, book_uuid, body, added_on, dirty FROM notes where uuid = ?", "43827b9a-c2b0-4c06-a290-97991c896653"), &n2.UUID, &n2.BookUUID, &n2.Body, &n2.AddedOn, &n2.Dirty)

		assert.Equal(t, n1.BookUUID, "js-book-uuid", "n1 BookUUID mismatch")
		assert.Equal(t, n1.Body, "n1 body", "n1 Body mismatch")
		assert.Equal(t, n1.Dirty, false, "n1 Dirty mismatch")
		assert.Equal(t, n1.EditedOn, int64(0), "n1 EditedOn mismatch")

		assert.Equal(t, n2.BookUUID, "linux-book-uuid", "n2 BookUUID mismatch")
		assert.Equal(t, n2.Body, "n2 body updated", "n2 Body mismatch")
		assert.Equal(t, n2.Dirty, true, "n2 Dirty mismatch")
		assert.NotEqual(t, n2.EditedOn, 0, "n2 EditedOn mismatch")
	})
}

func TestEditBook(t *testing.T) {
	t.Run("name flag", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		// Setup
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup1(t, db)

		// Execute
		testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "edit", "js", "-n", "js-edited")

		// Test
		var noteCount, bookCount int
		database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)

		assert.Equalf(t, bookCount, 2, "book count mismatch")
		assert.Equalf(t, noteCount, 1, "note count mismatch")

		var b1, b2 database.Book
		var n1 database.Note
		database.MustScan(t, "getting b1",
			db.QueryRow("SELECT uuid, label, usn, dirty FROM books WHERE uuid = ?", "js-book-uuid"), &b1.UUID, &b1.Label, &b1.USN, &b1.Dirty)
		database.MustScan(t, "getting b2",
			db.QueryRow("SELECT uuid, label, usn, dirty FROM books WHERE uuid = ?", "linux-book-uuid"), &b2.UUID, &b2.Label, &b2.USN, &b2.Dirty)
		database.MustScan(t, "getting n1",
			db.QueryRow("SELECT uuid, body, added_on, deleted, dirty, usn FROM notes WHERE book_uuid = ? AND uuid = ?", "js-book-uuid", "43827b9a-c2b0-4c06-a290-97991c896653"),
			&n1.UUID, &n1.Body, &n1.AddedOn, &n1.Deleted, &n1.Dirty, &n1.USN)

		assert.Equal(t, b1.UUID, "js-book-uuid", "b1 should have UUID")
		assert.Equal(t, b1.Label, "js-edited", "b1 Label mismatch")
		assert.Equal(t, b1.USN, 0, "b1 USN mismatch")
		assert.Equal(t, b1.Dirty, true, "b1 Dirty mismatch")

		assert.Equal(t, b2.UUID, "linux-book-uuid", "b2 should have UUID")
		assert.Equal(t, b2.Label, "linux", "b2 Label mismatch")
		assert.Equal(t, b2.USN, 0, "b2 USN mismatch")
		assert.Equal(t, b2.Dirty, false, "b2 Dirty mismatch")

		assert.Equal(t, n1.UUID, "43827b9a-c2b0-4c06-a290-97991c896653", "n1 UUID mismatch")
		assert.Equal(t, n1.Body, "Booleans have toString()", "n1 Body mismatch")
		assert.Equal(t, n1.AddedOn, int64(1515199943), "n1 AddedOn mismatch")
		assert.Equal(t, n1.Deleted, false, "n1 Deleted mismatch")
		assert.Equal(t, n1.Dirty, false, "n1 Dirty mismatch")
		assert.Equal(t, n1.USN, 0, "n1 USN mismatch")
	})
}

func TestRemoveNote(t *testing.T) {
	testCases := []struct {
		yesFlag bool
	}{
		{
			yesFlag: false,
		},
		{
			yesFlag: true,
		},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("--yes=%t", tc.yesFlag), func(t *testing.T) {
			_, opts := setupTestEnv(t)

			// Setup
			db, dbPath := database.InitTestFileDB(t)
			testutils.Setup2(t, db)

			// Execute
			if tc.yesFlag {
				testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "remove", "-y", "1")
			} else {
				testutils.MustWaitDnoteCmd(t, opts, testutils.ConfirmRemoveNote, binaryName, "--dbPath", dbPath, "remove", "1")
			}

			// Test
			var noteCount, bookCount, jsNoteCount, linuxNoteCount int
			database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
			database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)
			database.MustScan(t, "counting js notes", db.QueryRow("SELECT count(*) FROM notes WHERE book_uuid = ?", "js-book-uuid"), &jsNoteCount)
			database.MustScan(t, "counting linux notes", db.QueryRow("SELECT count(*) FROM notes WHERE book_uuid = ?", "linux-book-uuid"), &linuxNoteCount)

			assert.Equalf(t, bookCount, 2, "book count mismatch")
			assert.Equalf(t, noteCount, 3, "note count mismatch")
			assert.Equal(t, jsNoteCount, 2, "js book should have 2 notes")
			assert.Equal(t, linuxNoteCount, 1, "linux book book should have 1 note")

			var b1, b2 database.Book
			var n1, n2, n3 database.Note
			database.MustScan(t, "getting b1",
				db.QueryRow("SELECT label, deleted, usn FROM books WHERE uuid = ?", "js-book-uuid"),
				&b1.Label, &b1.Deleted, &b1.USN)
			database.MustScan(t, "getting b2",
				db.QueryRow("SELECT label, deleted, usn FROM books WHERE uuid = ?", "linux-book-uuid"),
				&b2.Label, &b2.Deleted, &b2.USN)
			database.MustScan(t, "getting n1",
				db.QueryRow("SELECT uuid, body, added_on, deleted, dirty, usn FROM notes WHERE book_uuid = ? AND uuid = ?", "js-book-uuid", "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f"),
				&n1.UUID, &n1.Body, &n1.AddedOn, &n1.Deleted, &n1.Dirty, &n1.USN)
			database.MustScan(t, "getting n2",
				db.QueryRow("SELECT uuid, body, added_on, deleted, dirty, usn FROM notes WHERE book_uuid = ? AND uuid = ?", "js-book-uuid", "43827b9a-c2b0-4c06-a290-97991c896653"),
				&n2.UUID, &n2.Body, &n2.AddedOn, &n2.Deleted, &n2.Dirty, &n2.USN)
			database.MustScan(t, "getting n3",
				db.QueryRow("SELECT uuid, body, added_on, deleted, dirty, usn FROM notes WHERE book_uuid = ? AND uuid = ?", "linux-book-uuid", "3e065d55-6d47-42f2-a6bf-f5844130b2d2"),
				&n3.UUID, &n3.Body, &n3.AddedOn, &n3.Deleted, &n3.Dirty, &n3.USN)

			assert.Equal(t, b1.Label, "js", "b1 label mismatch")
			assert.Equal(t, b1.Deleted, false, "b1 deleted mismatch")
			assert.Equal(t, b1.Dirty, false, "b1 Dirty mismatch")
			assert.Equal(t, b1.USN, 111, "b1 usn mismatch")

			assert.Equal(t, b2.Label, "linux", "b2 label mismatch")
			assert.Equal(t, b2.Deleted, false, "b2 deleted mismatch")
			assert.Equal(t, b2.Dirty, false, "b2 Dirty mismatch")
			assert.Equal(t, b2.USN, 122, "b2 usn mismatch")

			assert.Equal(t, n1.UUID, "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f", "n1 should have UUID")
			assert.Equal(t, n1.Body, "", "n1 body mismatch")
			assert.Equal(t, n1.Deleted, true, "n1 deleted mismatch")
			assert.Equal(t, n1.Dirty, true, "n1 Dirty mismatch")
			assert.Equal(t, n1.USN, 11, "n1 usn mismatch")

			assert.Equal(t, n2.UUID, "43827b9a-c2b0-4c06-a290-97991c896653", "n2 should have UUID")
			assert.Equal(t, n2.Body, "n2 body", "n2 body mismatch")
			assert.Equal(t, n2.Deleted, false, "n2 deleted mismatch")
			assert.Equal(t, n2.Dirty, false, "n2 Dirty mismatch")
			assert.Equal(t, n2.USN, 12, "n2 usn mismatch")

			assert.Equal(t, n3.UUID, "3e065d55-6d47-42f2-a6bf-f5844130b2d2", "n3 should have UUID")
			assert.Equal(t, n3.Body, "n3 body", "n3 body mismatch")
			assert.Equal(t, n3.Deleted, false, "n3 deleted mismatch")
			assert.Equal(t, n3.Dirty, false, "n3 Dirty mismatch")
			assert.Equal(t, n3.USN, 13, "n3 usn mismatch")
		})
	}
}

func TestRemoveBook(t *testing.T) {
	testCases := []struct {
		yesFlag bool
	}{
		{
			yesFlag: false,
		},
		{
			yesFlag: true,
		},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("--yes=%t", tc.yesFlag), func(t *testing.T) {
			_, opts := setupTestEnv(t)

			// Setup
			db, dbPath := database.InitTestFileDB(t)
			testutils.Setup2(t, db)

			// Execute
			if tc.yesFlag {
				testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "remove", "-y", "js")
			} else {
				testutils.MustWaitDnoteCmd(t, opts, testutils.ConfirmRemoveBook, binaryName, "--dbPath", dbPath, "remove", "js")
			}

			// Test
			var noteCount, bookCount, jsNoteCount, linuxNoteCount int
			database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
			database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)
			database.MustScan(t, "counting js notes", db.QueryRow("SELECT count(*) FROM notes WHERE book_uuid = ?", "js-book-uuid"), &jsNoteCount)
			database.MustScan(t, "counting linux notes", db.QueryRow("SELECT count(*) FROM notes WHERE book_uuid = ?", "linux-book-uuid"), &linuxNoteCount)

			assert.Equalf(t, bookCount, 2, "book count mismatch")
			assert.Equalf(t, noteCount, 3, "note count mismatch")
			assert.Equal(t, jsNoteCount, 2, "js book should have 2 notes")
			assert.Equal(t, linuxNoteCount, 1, "linux book book should have 1 note")

			var b1, b2 database.Book
			var n1, n2, n3 database.Note
			database.MustScan(t, "getting b1",
				db.QueryRow("SELECT label, dirty, deleted, usn FROM books WHERE uuid = ?", "js-book-uuid"),
				&b1.Label, &b1.Dirty, &b1.Deleted, &b1.USN)
			database.MustScan(t, "getting b2",
				db.QueryRow("SELECT label, dirty, deleted, usn FROM books WHERE uuid = ?", "linux-book-uuid"),
				&b2.Label, &b2.Dirty, &b2.Deleted, &b2.USN)
			database.MustScan(t, "getting n1",
				db.QueryRow("SELECT uuid, body, added_on, dirty, deleted, usn FROM notes WHERE book_uuid = ? AND uuid = ?", "js-book-uuid", "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f"),
				&n1.UUID, &n1.Body, &n1.AddedOn, &n1.Deleted, &n1.Dirty, &n1.USN)
			database.MustScan(t, "getting n2",
				db.QueryRow("SELECT uuid, body, added_on, dirty, deleted, usn FROM notes WHERE book_uuid = ? AND uuid = ?", "js-book-uuid", "43827b9a-c2b0-4c06-a290-97991c896653"),
				&n2.UUID, &n2.Body, &n2.AddedOn, &n2.Deleted, &n2.Dirty, &n2.USN)
			database.MustScan(t, "getting n3",
				db.QueryRow("SELECT uuid, body, added_on, dirty, deleted, usn FROM notes WHERE book_uuid = ? AND uuid = ?", "linux-book-uuid", "3e065d55-6d47-42f2-a6bf-f5844130b2d2"),
				&n3.UUID, &n3.Body, &n3.AddedOn, &n3.Deleted, &n3.Dirty, &n3.USN)

			assert.NotEqual(t, b1.Label, "js", "b1 label mismatch")
			assert.Equal(t, b1.Dirty, true, "b1 Dirty mismatch")
			assert.Equal(t, b1.Deleted, true, "b1 deleted mismatch")
			assert.Equal(t, b1.USN, 111, "b1 usn mismatch")

			assert.Equal(t, b2.Label, "linux", "b2 label mismatch")
			assert.Equal(t, b2.Dirty, false, "b2 Dirty mismatch")
			assert.Equal(t, b2.Deleted, false, "b2 deleted mismatch")
			assert.Equal(t, b2.USN, 122, "b2 usn mismatch")

			assert.Equal(t, n1.UUID, "f0d0fbb7-31ff-45ae-9f0f-4e429c0c797f", "n1 should have UUID")
			assert.Equal(t, n1.Body, "", "n1 body mismatch")
			assert.Equal(t, n1.Dirty, true, "n1 Dirty mismatch")
			assert.Equal(t, n1.Deleted, true, "n1 deleted mismatch")
			assert.Equal(t, n1.USN, 11, "n1 usn mismatch")

			assert.Equal(t, n2.UUID, "43827b9a-c2b0-4c06-a290-97991c896653", "n2 should have UUID")
			assert.Equal(t, n2.Body, "", "n2 body mismatch")
			assert.Equal(t, n2.Dirty, true, "n2 Dirty mismatch")
			assert.Equal(t, n2.Deleted, true, "n2 deleted mismatch")
			assert.Equal(t, n2.USN, 12, "n2 usn mismatch")

			assert.Equal(t, n3.UUID, "3e065d55-6d47-42f2-a6bf-f5844130b2d2", "n3 should have UUID")
			assert.Equal(t, n3.Body, "n3 body", "n3 body mismatch")
			assert.Equal(t, n3.Dirty, false, "n3 Dirty mismatch")
			assert.Equal(t, n3.Deleted, false, "n3 deleted mismatch")
			assert.Equal(t, n3.USN, 13, "n3 usn mismatch")
		})
	}
}

func TestDBPathFlag(t *testing.T) {
	// Helper function to verify database contents
	verifyDatabase := func(t *testing.T, dbPath, expectedBook, expectedNote string) *database.DB {
		ok, err := utils.FileExists(dbPath)
		if err != nil {
			t.Fatal(errors.Wrapf(err, "checking if custom db exists at %s", dbPath))
		}
		if !ok {
			t.Errorf("custom database was not created at %s", dbPath)
		}

		db, err := database.Open(dbPath)
		if err != nil {
			t.Fatal(errors.Wrapf(err, "opening db at %s", dbPath))
		}

		var noteCount, bookCount int
		database.MustScan(t, "counting books", db.QueryRow("SELECT count(*) FROM books"), &bookCount)
		database.MustScan(t, "counting notes", db.QueryRow("SELECT count(*) FROM notes"), &noteCount)

		assert.Equalf(t, bookCount, 1, fmt.Sprintf("%s book count mismatch", dbPath))
		assert.Equalf(t, noteCount, 1, fmt.Sprintf("%s note count mismatch", dbPath))

		var book database.Book
		database.MustScan(t, "getting book", db.QueryRow("SELECT label FROM books"), &book.Label)
		assert.Equalf(t, book.Label, expectedBook, fmt.Sprintf("%s book label mismatch", dbPath))

		var note database.Note
		database.MustScan(t, "getting note", db.QueryRow("SELECT body FROM notes"), &note.Body)
		assert.Equalf(t, note.Body, expectedNote, fmt.Sprintf("%s note body mismatch", dbPath))

		return db
	}

	// Setup - use two different custom database paths
	testDir, customOpts := setupTestEnv(t)
	customDBPath1 := fmt.Sprintf("%s/custom-test1.db", testDir)
	customDBPath2 := fmt.Sprintf("%s/custom-test2.db", testDir)

	// Execute - add different notes to each database
	testutils.RunDnoteCmd(t, customOpts, binaryName, "--dbPath", customDBPath1, "add", "db1-book", "-c", "content in db1")
	testutils.RunDnoteCmd(t, customOpts, binaryName, "--dbPath", customDBPath2, "add", "db2-book", "-c", "content in db2")

	// Test both databases
	db1 := verifyDatabase(t, customDBPath1, "db1-book", "content in db1")
	defer db1.Close()

	db2 := verifyDatabase(t, customDBPath2, "db2-book", "content in db2")
	defer db2.Close()

	// Verify that the databases are independent
	var db1HasDB2Book int
	db1.QueryRow("SELECT count(*) FROM books WHERE label = ?", "db2-book").Scan(&db1HasDB2Book)
	assert.Equal(t, db1HasDB2Book, 0, "db1 should not have db2's book")

	var db2HasDB1Book int
	db2.QueryRow("SELECT count(*) FROM books WHERE label = ?", "db1-book").Scan(&db2HasDB1Book)
	assert.Equal(t, db2HasDB1Book, 0, "db2 should not have db1's book")
}

func TestView(t *testing.T) {
	t.Run("view note by rowid", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		output := testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "view", "1")

		assert.Equal(t, strings.Contains(output, "Booleans have toString()"), true, "should contain note content")
		assert.Equal(t, strings.Contains(output, "book name"), true, "should show metadata")
	})

	t.Run("view note content only", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		output := testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "view", "1", "--content-only")

		assert.Equal(t, strings.Contains(output, "Booleans have toString()"), true, "should contain note content")
		assert.Equal(t, strings.Contains(output, "book name"), false, "should not show metadata")
	})

	t.Run("list books", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup1(t, db)

		output := testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "view")

		assert.Equal(t, strings.Contains(output, "js"), true, "should list js book")
		assert.Equal(t, strings.Contains(output, "linux"), true, "should list linux book")
	})

	t.Run("list notes in book", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup2(t, db)

		output := testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "view", "js")

		assert.Equal(t, strings.Contains(output, "n1 body"), true, "should list note 1")
		assert.Equal(t, strings.Contains(output, "n2 body"), true, "should list note 2")
	})

	t.Run("view note by book name and rowid", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		output := testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "view", "js", "2")

		assert.Equal(t, strings.Contains(output, "Date object implements mathematical comparisons"), true, "should contain note content")
		assert.Equal(t, strings.Contains(output, "book name"), true, "should show metadata")
	})

	t.Run("list notes with multibyte and cjk content", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		db, dbPath := database.InitTestFileDB(t)
		bUUID := "cjk-book-uuid"
		database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bUUID, "cjk")
		database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "n1", bUUID, "这是第一条工作总结了。\n这个工具看起来还是不错的。", 1515199943)

		output := testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "view", "cjk")

		assert.Equal(t, strings.Contains(output, "这是第一条工作总结了。"), true, "should display complete first line of Chinese note")
		assert.Equal(t, strings.Contains(output, "[---More---]"), true, "should show more indicator")
	})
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

func TestViewNameOnlyRejectedOutsideBookList(t *testing.T) {
	_, opts := setupTestEnv(t)

	testutils.RunDnoteCmd(t, opts, binaryName, "add", "linux", "-c", "check disk usage with df")

	testCases := [][]string{
		{"view", "linux", "--name-only"},
		{"view", "1", "--name-only"},
		{"view", "linux", "1", "--name-only"},
		{"view", "linux", "1", "--name-only", "--json"},
	}

	for _, args := range testCases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			cmd, stderr, stdout, err := testutils.NewDnoteCmd(opts, binaryName, args...)
			if err != nil {
				t.Fatal(errors.Wrap(err, "getting command"))
			}

			assert.NotEqual(t, cmd.Run(), nil, "command should fail")
			assert.Equal(t, strings.Contains(stderr.String(), "--name-only flag is only valid when viewing books"), true, "error message mismatch")
			assert.Equal(t, stdout.String(), "", "errors should not be printed to stdout")
		})
	}
}

func TestUpgradeCheck_defaultOff(t *testing.T) {
	testDir, opts := setupTestEnv(t)

	testutils.RunDnoteCmd(t, opts, binaryName, "view")

	cfg, err := os.ReadFile(filepath.Join(testDir, consts.DnoteDirName, consts.ConfigFilename))
	if err != nil {
		t.Fatal(errors.Wrap(err, "reading config"))
	}
	assert.Equal(t, strings.Contains(string(cfg), "enableUpgradeCheck: false"), true,
		fmt.Sprintf("new config should disable upgrade check. got:\n%s", cfg))
}

// runNonInteractive runs dnote with stdin connected to the given file instead
// of a terminal. It fails the test if the
// command doesn't exit within 10 seconds, for example because it is waiting for
// a prompt answer or an editor that nobody can see.
func runNonInteractive(t *testing.T, opts testutils.RunDnoteCmdOptions, stdin *os.File, arg ...string) (string, string, error) {
	t.Logf("running: %s %s", binaryName, strings.Join(arg, " "))

	cmd, stderr, stdout, err := testutils.NewDnoteCmd(opts, binaryName, arg...)
	if err != nil {
		t.Fatal(errors.Wrap(err, "getting command"))
	}
	cmd.Stdin = stdin

	if err := cmd.Start(); err != nil {
		t.Fatal(errors.Wrap(err, "starting command"))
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
		t.Fatal(errors.Wrap(err, "opening dev null"))
	}
	t.Cleanup(func() { f.Close() })

	return f
}

// pipeWith returns the read end of a pipe containing content, already closed
// for writing, like `echo content | dnote ...`.
func pipeWith(t *testing.T, content string) *os.File {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(errors.Wrap(err, "creating pipe"))
	}
	if _, err := w.WriteString(content); err != nil {
		t.Fatal(errors.Wrap(err, "writing to pipe"))
	}
	w.Close()
	t.Cleanup(func() { r.Close() })

	return r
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
		t.Fatal(errors.Wrap(err, "reading config"))
	}
	cfg = []byte(strings.Replace(string(cfg), "enableUpgradeCheck: false", "enableUpgradeCheck: true", 1))
	if err := os.WriteFile(cfgPath, cfg, 0644); err != nil {
		t.Fatal(errors.Wrap(err, "writing config"))
	}

	db := database.OpenTestDB(t, testDir)
	database.MustExec(t, "making upgrade check due", db,
		"UPDATE system SET value = ? WHERE key = ?", 1, consts.SystemLastUpgrade)

	// Execute with a stdin pipe that is never written to or closed.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(errors.Wrap(err, "creating pipe"))
	}
	defer r.Close()
	defer w.Close()

	stdout, stderr, err := runNonInteractive(t, opts, r, "add", "js", "-c", "foo")
	output := stdout + stderr
	if err != nil {
		t.Fatal(errors.Wrap(err, "running add"))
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

// useStuckEditor configures an editor that never exits, like a real editor
// that nobody can see or close. If dnote opened it, runNonInteractive would
// time out.
func useStuckEditor(t *testing.T, testDir string) {
	dir := filepath.Join(testDir, consts.DnoteDirName)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(errors.Wrap(err, "creating dnote dir"))
	}
	editor := filepath.Join(testDir, "stuck-editor")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\nsleep 30\n"), 0755); err != nil {
		t.Fatal(errors.Wrap(err, "writing editor script"))
	}
	cfg := fmt.Sprintf("editor: %s\napiEndpoint: http://127.0.0.1:0/api\nenableUpgradeCheck: false\n", editor)
	if err := os.WriteFile(filepath.Join(dir, consts.ConfigFilename), []byte(cfg), 0644); err != nil {
		t.Fatal(errors.Wrap(err, "writing config"))
	}
}

// Without a terminal, add and edit must never open an editor. They read piped
// input, or fail fast when there is none.
func TestNonInteractive_noEditor(t *testing.T) {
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
			t.Fatal(errors.Wrap(err, "running edit"))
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
			t.Fatal(errors.Wrap(err, "running edit"))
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

// readJSON parses dnote --json output, failing the test if it isn't valid.
func readJSON(t *testing.T, stdout string, v interface{}) {
	if err := json.Unmarshal([]byte(stdout), v); err != nil {
		t.Fatal(errors.Wrapf(err, "parsing JSON output:\n%s", stdout))
	}
}

// TestNonInteractive_session runs several commands in a row against the same
// notes, none of them in a terminal, with an editor that would never exit and
// an upgrade check that is enabled and due. Every step must finish without waiting for input.
func TestNonInteractive_session(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	useStuckEditor(t, testDir)

	// Enable the upgrade check, and make it due once the database exists.
	cfgPath := filepath.Join(testDir, consts.DnoteDirName, consts.ConfigFilename)
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(errors.Wrap(err, "reading config"))
	}
	cfg = []byte(strings.Replace(string(cfg), "enableUpgradeCheck: false", "enableUpgradeCheck: true", 1))
	if err := os.WriteFile(cfgPath, cfg, 0644); err != nil {
		t.Fatal(errors.Wrap(err, "writing config"))
	}
	if _, _, err := runNonInteractive(t, opts, devNull(t), "view"); err != nil {
		t.Fatal(errors.Wrap(err, "initializing"))
	}
	db := database.OpenTestDB(t, testDir)
	database.MustExec(t, "making upgrade check due", db,
		"UPDATE system SET value = ? WHERE key = ?", 1, consts.SystemLastUpgrade)

	// An open stdin pipe that never sends anything.
	silentIn, silentInWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(errors.Wrap(err, "creating pipe"))
	}
	defer silentIn.Close()
	defer silentInWriter.Close()

	var allOutput strings.Builder
	run := func(stdin *os.File, arg ...string) string {
		stdout, stderr, err := runNonInteractive(t, opts, stdin, arg...)
		allOutput.WriteString(stdout + stderr)
		if err != nil {
			t.Fatal(errors.Wrapf(err, "running dnote %s: %s", strings.Join(arg, " "), stderr))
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
			t.Fatal(errors.Wrap(err, "running add"))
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
			t.Fatal(errors.Wrap(err, "running add"))
		}

		for _, args := range [][]string{{"view", "--json"}, {"view", "js", "--json"}, {"view", "1", "--json"}, {"find", "foo", "--json"}} {
			stdout, _, err := runNonInteractive(t, opts, devNull(t), args...)
			if err != nil {
				t.Fatal(errors.Wrapf(err, "running %s", strings.Join(args, " ")))
			}
			var v interface{}
			readJSON(t, stdout, &v)
		}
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
