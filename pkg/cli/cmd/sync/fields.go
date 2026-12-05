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

package sync

import (
	"fmt"
	"strings"

	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/fields"
)

// Sync of note fields
//
// A note's fields are in notes.fields. notes.synced_fields holds the fields
// as the server last had them, and is the base of a three-way merge when the
// note is pulled. A note whose fields differ from its synced_fields has field
// changes that the server does not have yet, whether or not it is dirty.
//
// The base only moves to what the server confirmed: the fields of a pulled
// note, or the fields in the server's response to a push. Pushes send only the
// difference from the base, so that they never overwrite field changes made
// on the server by others in the meantime.
//
// A server that does not announce types.FeatureFields gets no fields at all.
// Field changes then stay unsent, with a warning, and everything else syncs
// as before.

// fieldsMerge is the result of merging the server's fields of a note into the
// local copy.
type fieldsMerge struct {
	fields    string
	synced    string
	conflicts []fields.Conflict
}

// mergeServerFields merges the server's fields of a note into the local
// copy. A nil server means the server did not send fields: the local fields
// and their base stay as they are.
func mergeServerFields(local database.Note, server *fields.Fields) (fieldsMerge, error) {
	if server == nil {
		return fieldsMerge{fields: orEmptyFields(local.Fields), synced: orEmptyFields(local.SyncedFields)}, nil
	}

	base, err := fields.Parse(local.SyncedFields)
	if err != nil {
		return fieldsMerge{}, fmt.Errorf("decoding the synced fields of note %s: %w", local.UUID, err)
	}
	cur, err := fields.Parse(local.Fields)
	if err != nil {
		return fieldsMerge{}, fmt.Errorf("decoding the fields of note %s: %w", local.UUID, err)
	}

	merged, conflicts := fields.Merge(base, cur, *server)

	return fieldsMerge{
		fields:    merged.String(),
		synced:    server.String(),
		conflicts: conflicts,
	}, nil
}

// reportFieldsConflict returns the body with a report of the field
// conflicts before it, in the format of the other sync conflicts. The merge
// kept the server's values, so the report keeps the local ones.
func reportFieldsConflict(body string, conflicts []fields.Conflict) string {
	var builder strings.Builder

	builder.WriteString(conflictLabelLocal)
	for _, c := range conflicts {
		builder.WriteString(fields.Format(c.Key, c.Local))
		builder.WriteString("\n")
	}
	builder.WriteString(conflictLabelDivide)
	for _, c := range conflicts {
		builder.WriteString(fields.Format(c.Key, c.Server))
		builder.WriteString("\n")
	}
	builder.WriteString(conflictLabelServer)
	builder.WriteString("\n")
	builder.WriteString(body)

	return builder.String()
}

// fieldsToSend returns the local fields of a note, and the change to them
// that the server does not have yet.
func fieldsToSend(note database.Note) (fields.Fields, fields.Patch, error) {
	base, err := fields.Parse(note.SyncedFields)
	if err != nil {
		return nil, fields.Patch{}, fmt.Errorf("decoding the synced fields of note %s: %w", note.UUID, err)
	}
	cur, err := fields.Parse(note.Fields)
	if err != nil {
		return nil, fields.Patch{}, fmt.Errorf("decoding the fields of note %s: %w", note.UUID, err)
	}

	return cur, fields.Diff(base, cur), nil
}

// saveSentFields records the fields that the server has after a push. resp is
// the server's copy from the response. If the response has no fields, the
// server has the fields that were sent.
func saveSentFields(tx *database.DB, uuid string, sent fields.Fields, resp *fields.Fields) error {
	f := sent
	if resp != nil {
		f = *resp
	}

	if _, err := tx.Exec("UPDATE notes SET fields = ?, synced_fields = ? WHERE uuid = ?", f.String(), f.String(), uuid); err != nil {
		return fmt.Errorf("saving the synced fields of note %s: %w", uuid, err)
	}

	return nil
}

// countUnsentFields counts the notes with field changes that the server does
// not have yet.
func countUnsentFields(tx *database.DB) (int, error) {
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM notes WHERE NOT deleted AND fields != synced_fields").Scan(&count); err != nil {
		return 0, fmt.Errorf("counting notes with unsent fields: %w", err)
	}

	return count, nil
}

func orEmptyFields(s string) string {
	if s == "" {
		return "{}"
	}

	return s
}
