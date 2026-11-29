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

package view

import (
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
)

func TestFindByUUID(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	bookUUID := "8f3c1e2a-5b6d-4c7e-9f0a-1b2c3d4e5f60"
	noteUUID := "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b"
	deletedUUID := "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bookUUID, "golang")
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "first-note-uuid", bookUUID, "n1", 1)
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", noteUUID, bookUUID, "n2", 2)
	database.MustExec(t, "inserting deleted note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, deleted) VALUES (?, ?, ?, ?, ?)", deletedUUID, bookUUID, "n3", 3, true)

	ctx := context.DnoteCtx{DB: db}

	got, err := findByUUID(ctx, noteUUID)
	assert.Equal(t, err, nil, "should find the note")
	assert.Equal(t, got, newNoteResource(2), "note mismatch")

	got, err = findByUUID(ctx, bookUUID)
	assert.Equal(t, err, nil, "should find the book")
	assert.Equal(t, got, newBookResource("golang"), "book mismatch")

	_, err = findByUUID(ctx, deletedUUID)
	assert.Equal(t, database.IsNotFound(err), true, "deleted note should not be found")
}
