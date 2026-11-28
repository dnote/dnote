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
	"database/sql"
	"strconv"
	"strings"

	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/pkg/errors"
)

// NoteID identifies a note by its rowid or its uuid
type NoteID struct {
	RowID int
	UUID  string
}

// ParseNoteID parses s as a note rowid or uuid, and reports whether it is either
func ParseNoteID(s string) (NoteID, bool) {
	if utils.IsUUID(s) {
		return NoteID{UUID: strings.ToLower(s)}, true
	}
	if !utils.IsNumber(s) {
		return NoteID{}, false
	}

	rowID, err := strconv.Atoi(s)
	if err != nil {
		return NoteID{}, false
	}

	return NoteID{RowID: rowID}, true
}

func (id NoteID) String() string {
	if id.UUID != "" {
		return id.UUID
	}

	return strconv.Itoa(id.RowID)
}

// where returns a condition on the notes table that matches the note, and its argument
func (id NoteID) where() (string, interface{}) {
	if id.UUID != "" {
		return "notes.uuid = ?", id.UUID
	}

	return "notes.rowid = ?", id.RowID
}

// Target is the note or book that a command argument refers to. One of Note and Book is set.
type Target struct {
	Note *NoteInfo
	Book *BookInfo
}

// FindNote returns the active note with the given rowid or uuid
func FindNote(db *DB, arg string) (NoteInfo, error) {
	id, ok := ParseNoteID(arg)
	if !ok {
		return NoteInfo{}, NotFoundf("note %s not found", arg)
	}

	return GetNoteInfo(db, id)
}

// FindTarget returns the note or book that arg refers to: a note rowid or uuid, or a book uuid or name
func FindTarget(db *DB, arg string) (Target, error) {
	if id, ok := ParseNoteID(arg); ok {
		note, err := GetNoteInfo(db, id)
		if err == nil {
			return Target{Note: &note}, nil
		}
		if id.UUID == "" || !IsNotFound(err) {
			return Target{}, err
		}
	}

	book, err := FindBook(db, arg)
	if err != nil {
		return Target{}, err
	}

	return Target{Book: &book}, nil
}

// FindBook returns the active book with the given uuid or name
func FindBook(db *DB, arg string) (BookInfo, error) {
	uuid := strings.ToLower(arg)

	// A uuid match wins over a book named with that uuid.
	var book BookInfo
	err := db.QueryRow(`SELECT rowid, uuid, label FROM books
			WHERE (uuid = ? OR label = ?) AND deleted = false
			ORDER BY uuid = ? DESC LIMIT 1`, uuid, arg, uuid).
		Scan(&book.RowID, &book.UUID, &book.Name)
	if err == sql.ErrNoRows {
		return book, NotFoundf("book '%s' not found", arg)
	} else if err != nil {
		return book, errors.Wrap(err, "finding the book")
	}

	return book, nil
}
