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

package migrate

import (
	"fmt"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
)

// fieldValues returns the note_field_values rows of a note as "key=value".
func fieldValues(t *testing.T, db *database.DB, uuid string) []string {
	t.Helper()

	rows, err := db.Query(`SELECT v.key, v.value FROM note_field_values v
		INNER JOIN notes ON notes.rowid = v.note_rowid
		WHERE notes.uuid = ? ORDER BY v.key, v.value`, uuid)
	if err != nil {
		t.Fatal(fmt.Errorf("querying note_field_values: %w", err))
	}
	defer rows.Close()

	ret := []string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		ret = append(ret, k+"="+v)
	}

	return ret
}

func TestLocalMigration17(t *testing.T) {
	// set up: a schema 16 database with a note
	db := database.InitTestMemoryDBRaw(t, "./fixtures/local-17-pre-schema.sql")
	ctx := context.InitTestCtxWithDB(t, db)

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "b1-uuid", "js")
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, usn, dirty) VALUES (?, ?, ?, ?, ?, ?)", "n1-uuid", "b1-uuid", "n1 body", 1, 3, false)

	// execute
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(fmt.Errorf("beginning a transaction: %w", err))
	}
	if err := lm17.run(ctx, tx); err != nil {
		tx.Rollback()
		t.Fatal(fmt.Errorf("failed to run: %w", err))
	}
	tx.Commit()

	// test: the existing note is unchanged and has no fields, synced
	var body, fields, synced string
	var usn int
	var dirty bool
	database.MustScan(t, "scanning n1", db.QueryRow("SELECT body, usn, dirty, fields, synced_fields FROM notes WHERE uuid = ?", "n1-uuid"),
		&body, &usn, &dirty, &fields, &synced)
	assert.Equal(t, body, "n1 body", "body mismatch")
	assert.Equal(t, usn, 3, "usn mismatch")
	assert.Equal(t, dirty, false, "dirty mismatch")
	assert.Equal(t, fields, "{}", "fields mismatch")
	assert.Equal(t, synced, "{}", "synced_fields mismatch")
	assert.DeepEqual(t, fieldValues(t, db, "n1-uuid"), []string{}, "n1 should have no field values")

	// test: the triggers keep note_field_values in step with notes.fields
	database.MustExec(t, "inserting n2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, fields) VALUES (?, ?, ?, ?, ?)",
		"n2-uuid", "b1-uuid", "n2 body", 1, `{"status":"inbox","tags":["a","b"]}`)
	assert.DeepEqual(t, fieldValues(t, db, "n2-uuid"), []string{"status=inbox", "tags=a", "tags=b"}, "after insert")

	database.MustExec(t, "updating n2 fields", db, "UPDATE notes SET fields = ? WHERE uuid = ?", `{"status":"done"}`, "n2-uuid")
	assert.DeepEqual(t, fieldValues(t, db, "n2-uuid"), []string{"status=done"}, "after update of fields")

	database.MustExec(t, "updating n2 body", db, "UPDATE notes SET body = ? WHERE uuid = ?", "n2 new body", "n2-uuid")
	assert.DeepEqual(t, fieldValues(t, db, "n2-uuid"), []string{"status=done"}, "after update of body")

	database.MustExec(t, "writing invalid fields", db, "UPDATE notes SET fields = ? WHERE uuid = ?", "not json", "n2-uuid")
	assert.DeepEqual(t, fieldValues(t, db, "n2-uuid"), []string{}, "invalid JSON should index nothing, not fail")

	database.MustExec(t, "updating n2 fields", db, "UPDATE notes SET fields = ? WHERE uuid = ?", `{"x":"1"}`, "n2-uuid")
	var count int
	database.MustScan(t, "counting rows", db.QueryRow("SELECT count(*) FROM note_field_values"), &count)
	assert.Equal(t, count, 1, "row count before delete")

	database.MustExec(t, "deleting n2", db, "DELETE FROM notes WHERE uuid = ?", "n2-uuid")
	database.MustScan(t, "counting rows", db.QueryRow("SELECT count(*) FROM note_field_values"), &count)
	assert.Equal(t, count, 0, "row count after delete")
}
