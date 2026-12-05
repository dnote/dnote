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

package database

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/fields"
)

// NotFoundError is an error for a note or book that does not exist
type NotFoundError struct{ msg string }

func (e NotFoundError) Error() string { return e.msg }

// NotFoundf returns a NotFoundError with the formatted message
func NotFoundf(format string, v ...any) error {
	return NotFoundError{msg: fmt.Sprintf(format, v...)}
}

// IsNotFound reports whether err, or the error it wraps, is a NotFoundError
func IsNotFound(err error) bool {
	var nfErr NotFoundError
	return errors.As(err, &nfErr)
}

// GetSystem scans the given system configuration record onto the destination
func GetSystem(db *DB, key string, dest any) error {
	if err := db.QueryRow("SELECT value FROM system WHERE key = ?", key).Scan(dest); err != nil {
		return fmt.Errorf("finding system configuration record: %w", err)
	}

	return nil
}

// InsertSystem inserets a system configuration
func InsertSystem(db *DB, key, val string) error {
	if _, err := db.Exec("INSERT INTO system (key, value) VALUES (? , ?);", key, val); err != nil {
		return fmt.Errorf("saving system config: %w", err)
	}

	return nil
}

// UpsertSystem inserts or updates a system configuration
func UpsertSystem(db *DB, key, val string) error {
	var count int
	if err := db.QueryRow("SELECT count(*) FROM system WHERE key = ?", key).Scan(&count); err != nil {
		return fmt.Errorf("counting system record: %w", err)
	}

	if count == 0 {
		if _, err := db.Exec("INSERT INTO system (key, value) VALUES (? , ?);", key, val); err != nil {
			return fmt.Errorf("saving system config: %w", err)
		}
	} else {
		if _, err := db.Exec("UPDATE system SET value = ? WHERE key = ?", val, key); err != nil {
			return fmt.Errorf("updating system config: %w", err)
		}
	}

	return nil
}

// UpdateSystem updates a system configuration
func UpdateSystem(db *DB, key, val any) error {
	if _, err := db.Exec("UPDATE system SET value = ? WHERE key = ?", val, key); err != nil {
		return fmt.Errorf("updating system config: %w", err)
	}

	return nil
}

// DeleteSystem delets the given system record
func DeleteSystem(db *DB, key string) error {
	if _, err := db.Exec("DELETE FROM system WHERE key = ?", key); err != nil {
		return fmt.Errorf("deleting system config: %w", err)
	}

	return nil
}

// NoteInfo is a basic information about a note
type NoteInfo struct {
	RowID     int
	BookLabel string
	UUID      string
	Content   string
	AddedOn   int64
	EditedOn  int64
	// Fields is the note's fields as a JSON object. Empty means no fields.
	Fields string
}

// GetNoteInfo returns a NoteInfo for the note with the given noteRowID
func GetNoteInfo(db *DB, noteRowID int) (NoteInfo, error) {
	var ret NoteInfo

	err := db.QueryRow(`SELECT books.label, notes.uuid, notes.body, notes.added_on, notes.edited_on, notes.rowid, notes.fields
			FROM notes
			INNER JOIN books ON books.uuid = notes.book_uuid
			WHERE notes.rowid = ? AND notes.deleted = false`, noteRowID).
		Scan(&ret.BookLabel, &ret.UUID, &ret.Content, &ret.AddedOn, &ret.EditedOn, &ret.RowID, &ret.Fields)
	if err == sql.ErrNoRows {
		return ret, NotFoundf("note %d not found", noteRowID)
	} else if err != nil {
		return ret, fmt.Errorf("querying the note: %w", err)
	}

	return ret, nil
}

// BookInfo is a basic information about a book
type BookInfo struct {
	RowID int
	UUID  string
	Name  string
}

// GetBookInfo returns a BookInfo for the book with the given uuid
func GetBookInfo(db *DB, uuid string) (BookInfo, error) {
	var ret BookInfo

	err := db.QueryRow(`SELECT books.rowid, books.uuid, books.label
			FROM books
			WHERE books.uuid = ? AND books.deleted = false`, uuid).
		Scan(&ret.RowID, &ret.UUID, &ret.Name)
	if err == sql.ErrNoRows {
		return ret, NotFoundf("book %s not found", uuid)
	} else if err != nil {
		return ret, fmt.Errorf("querying the note: %w", err)
	}

	return ret, nil
}

// CountBookNotes returns the number of notes in the book with the given uuid,
// excluding deleted ones
func CountBookNotes(db *DB, bookUUID string) (int, error) {
	var ret int
	err := db.QueryRow("SELECT count(*) FROM notes WHERE book_uuid = ? AND deleted = ?", bookUUID, false).Scan(&ret)
	if err != nil {
		return 0, fmt.Errorf("counting notes: %w", err)
	}

	return ret, nil
}

// GetBookUUID returns a uuid of a book given a label
func GetBookUUID(db *DB, label string) (string, error) {
	var ret string
	err := db.QueryRow("SELECT uuid FROM books WHERE label = ?", label).Scan(&ret)
	if err == sql.ErrNoRows {
		return ret, NotFoundf("book '%s' not found", label)
	} else if err != nil {
		return ret, fmt.Errorf("querying the book: %w", err)
	}

	return ret, nil
}

// UpdateBookName updates a book name
func UpdateBookName(db *DB, uuid string, name string) error {
	_, err := db.Exec(`UPDATE books
		SET label = ?, dirty = ?
		WHERE uuid = ?`, name, true, uuid)
	if err != nil {
		return fmt.Errorf("updating the book: %w", err)
	}

	return nil
}

// GetActiveNote gets the note which has the given rowid and is not deleted
func GetActiveNote(db *DB, rowid int) (Note, error) {
	var ret Note

	err := db.QueryRow(`SELECT
		rowid,
		uuid,
		book_uuid,
		body,
		added_on,
		edited_on,
		usn,
		deleted,
		dirty
	FROM notes WHERE rowid = ? AND deleted = false;`, rowid).Scan(
		&ret.RowID,
		&ret.UUID,
		&ret.BookUUID,
		&ret.Body,
		&ret.AddedOn,
		&ret.EditedOn,
		&ret.USN,
		&ret.Deleted,
		&ret.Dirty,
	)

	if err == sql.ErrNoRows {
		return ret, err
	} else if err != nil {
		return ret, fmt.Errorf("finding the note: %w", err)
	}

	return ret, nil
}

// UpdateNoteContent updates the note content and marks the note as dirty
func UpdateNoteContent(db *DB, c clock.Clock, rowID int, content string) error {
	ts := c.Now().UnixNano()

	_, err := db.Exec(`UPDATE notes
			SET body = ?, edited_on = ?, dirty = ?
			WHERE rowid = ?`, content, ts, true, rowID)
	if err != nil {
		return fmt.Errorf("updating the note: %w", err)
	}

	return nil
}

// UpdateNoteBook moves the note to a different book and marks the note as dirty
func UpdateNoteBook(db *DB, c clock.Clock, rowID int, bookUUID string) error {
	ts := c.Now().UnixNano()

	_, err := db.Exec(`UPDATE notes
			SET book_uuid = ?, edited_on = ?, dirty = ?
			WHERE rowid = ?`, bookUUID, ts, true, rowID)
	if err != nil {
		return fmt.Errorf("updating the note: %w", err)
	}

	return nil
}

// UpdateNoteFields applies a patch to the fields of a note, refusing to add
// to or remove from a field holding a string. It reads the fields in db, so
// that run in a transaction concurrent changes are not lost. A patch that
// leaves the fields as they are writes nothing; otherwise the note is marked
// dirty.
func UpdateNoteFields(db *DB, c clock.Clock, rowID int, patch fields.Patch) error {
	var s string
	if err := db.QueryRow("SELECT fields FROM notes WHERE rowid = ?", rowID).Scan(&s); err != nil {
		return fmt.Errorf("reading the fields: %w", err)
	}
	cur, err := fields.Parse(s)
	if err != nil {
		return fmt.Errorf("reading the fields: %w", err)
	}

	next, err := fields.ApplyStrict(cur, patch)
	if err != nil {
		return err
	}
	if next.Equal(cur) {
		return nil
	}

	if _, err := db.Exec("UPDATE notes SET fields = ?, edited_on = ?, dirty = ? WHERE rowid = ?",
		next.String(), c.Now().UnixNano(), true, rowID); err != nil {
		return fmt.Errorf("updating the fields: %w", err)
	}

	return nil
}
