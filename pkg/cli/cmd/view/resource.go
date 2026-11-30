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
	"database/sql"
	"fmt"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
)

// resourceKind is the kind of a resource.
type resourceKind int

const (
	resourceNote resourceKind = iota + 1
	resourceBook
)

// resource is a note or a book.
type resource struct {
	kind      resourceKind
	noteRowID int    // set if kind is resourceNote
	bookLabel string // set if kind is resourceBook
}

func newNoteResource(rowID int) resource {
	return resource{kind: resourceNote, noteRowID: rowID}
}

func newBookResource(label string) resource {
	return resource{kind: resourceBook, bookLabel: label}
}

// findByUUID returns the note or the book with a uuid.
func findByUUID(ctx context.DnoteCtx, uuid string) (resource, error) {
	var rowID int
	err := ctx.DB.QueryRow("SELECT rowid FROM notes WHERE uuid = ? AND deleted = false", uuid).Scan(&rowID)
	if err == nil {
		return newNoteResource(rowID), nil
	} else if err != sql.ErrNoRows {
		return resource{}, fmt.Errorf("querying the note: %w", err)
	}

	label, err := getBookLabel(ctx, uuid)
	if database.IsNotFound(err) {
		return resource{}, database.NotFoundf("note or book %s not found", uuid)
	} else if err != nil {
		return resource{}, err
	}

	return newBookResource(label), nil
}
