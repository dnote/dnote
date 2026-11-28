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

package output

import (
	"encoding/json"
	"io"
	"time"

	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/pkg/errors"
)

// BookJSON is the JSON representation of a book
type BookJSON struct {
	UUID      string `json:"uuid"`
	Label     string `json:"label"`
	NoteCount int    `json:"note_count"`
}

// NoteJSON is the JSON representation of a note
type NoteJSON struct {
	ID       int        `json:"id"`
	UUID     string     `json:"uuid"`
	Book     string     `json:"book"`
	Body     string     `json:"body"`
	AddedOn  time.Time  `json:"added_on"`
	EditedOn *time.Time `json:"edited_on"`
}

// NewNoteJSON converts a NoteInfo into its JSON representation.
// Timestamps are stored as unix nanoseconds and are emitted in UTC.
func NewNoteJSON(info database.NoteInfo) NoteJSON {
	ret := NoteJSON{
		ID:      info.RowID,
		UUID:    info.UUID,
		Book:    info.BookLabel,
		Body:    info.Content,
		AddedOn: time.Unix(0, info.AddedOn).UTC(),
	}

	if info.EditedOn != 0 {
		editedOn := time.Unix(0, info.EditedOn).UTC()
		ret.EditedOn = &editedOn
	}

	return ret
}

// JSON writes v to w as indented JSON followed by a newline
func JSON(w io.Writer, v interface{}) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	if err := enc.Encode(v); err != nil {
		return errors.Wrap(err, "encoding json")
	}

	return nil
}
