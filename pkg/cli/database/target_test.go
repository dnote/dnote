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

package database

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/pkg/errors"
)

func TestParseNoteID(t *testing.T) {
	testCases := []struct {
		input      string
		expected   NoteID
		expectedOK bool
	}{
		{"12", NoteID{RowID: 12}, true},
		{"5ab7d8bd-11da-42ed-af75-cf1db8f46f8b", NoteID{UUID: "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b"}, true},
		{"5AB7D8BD-11DA-42ED-AF75-CF1DB8F46F8B", NoteID{UUID: "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b"}, true},
		{"js", NoteID{}, false},
		{"5ab7d8bd-11da", NoteID{}, false},
		{"99999999999999999999", NoteID{}, false},
	}

	for _, tc := range testCases {
		t.Run(tc.input, func(t *testing.T) {
			got, ok := ParseNoteID(tc.input)
			assert.Equal(t, ok, tc.expectedOK, "ok mismatch")
			assert.Equal(t, got, tc.expected, "id mismatch")
		})
	}
}

func TestFindTarget(t *testing.T) {
	db := InitTestMemoryDB(t)
	noteUUID := "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b"
	deletedNoteUUID := "0f2c6b8e-3d1a-4c5e-9b7f-2a4d6e8c0b1a"
	bookUUID := "9d3e1c2b-7a4f-4e8d-b6c5-1f0a2e3d4c5b"
	uuidNamedBookUUID := "2b4c6d8e-1a3b-4c5d-8e7f-0a1b2c3d4e5f"
	uuidName := "7c1b2a3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bookUUID, "js")
	MustExec(t, "inserting uuid-named book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", uuidNamedBookUUID, uuidName)
	MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, deleted) VALUES (?, ?, ?, ?, ?)", noteUUID, bookUUID, "n1", 1542058875, false)
	MustExec(t, "inserting deleted note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, deleted) VALUES (?, ?, ?, ?, ?)", deletedNoteUUID, bookUUID, "", 1542058875, true)

	var noteRowID int
	MustScan(t, "getting rowid", db.QueryRow("SELECT rowid FROM notes WHERE uuid = ?", noteUUID), &noteRowID)

	noteCases := []string{fmt.Sprint(noteRowID), noteUUID, strings.ToUpper(noteUUID)}
	for _, arg := range noteCases {
		t.Run(arg, func(t *testing.T) {
			got, err := FindTarget(db, arg)
			if err != nil {
				t.Fatal(errors.Wrap(err, "executing"))
			}
			assert.Equal(t, got.Book == nil, true, "book should not be set")
			assert.Equal(t, got.Note.UUID, noteUUID, "note uuid mismatch")
			assert.Equal(t, got.Note.RowID, noteRowID, "note rowid mismatch")
			assert.Equal(t, got.Note.BookUUID, bookUUID, "book uuid mismatch")
			assert.Equal(t, got.Note.BookLabel, "js", "book label mismatch")
			assert.Equal(t, got.Note.Content, "n1", "content mismatch")
		})
	}

	bookCases := []struct {
		arg  string
		uuid string
	}{
		{"js", bookUUID},
		{bookUUID, bookUUID},
		{strings.ToUpper(bookUUID), bookUUID},
		// a uuid that is no note's is a book's uuid or name
		{uuidName, uuidNamedBookUUID},
	}
	for _, tc := range bookCases {
		t.Run(tc.arg, func(t *testing.T) {
			got, err := FindTarget(db, tc.arg)
			if err != nil {
				t.Fatal(errors.Wrap(err, "executing"))
			}
			assert.Equal(t, got.Note == nil, true, "note should not be set")
			assert.Equal(t, got.Book.UUID, tc.uuid, "book uuid mismatch")
		})
	}

	for _, arg := range []string{"999", deletedNoteUUID, "nosuchbook"} {
		t.Run(arg+" not found", func(t *testing.T) {
			_, err := FindTarget(db, arg)
			assert.Equal(t, IsNotFound(err), true, fmt.Sprintf("expected not found, got %v", err))
		})
	}

	t.Run("book uuid wins over a book named with it", func(t *testing.T) {
		db := InitTestMemoryDB(t)
		MustExec(t, "inserting named book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", uuidNamedBookUUID, bookUUID)
		MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bookUUID, "js")

		got, err := FindBook(db, bookUUID)
		if err != nil {
			t.Fatal(errors.Wrap(err, "executing"))
		}
		assert.Equal(t, got.Name, "js", "should find the book with the uuid")
	})

	t.Run("FindNote with a book", func(t *testing.T) {
		_, err := FindNote(db, bookUUID)
		assert.Equal(t, IsNotFound(err), true, fmt.Sprintf("expected not found, got %v", err))
	})
}
