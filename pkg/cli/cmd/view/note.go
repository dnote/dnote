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

package view

import (
	"io"
	"strconv"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/pkg/errors"
)

func getNote(ctx context.DnoteCtx, noteRowIDArg string) (database.NoteInfo, error) {
	noteRowID, err := strconv.Atoi(noteRowIDArg)
	if err != nil {
		return database.NoteInfo{}, errors.Wrap(err, "invalid rowid")
	}

	return database.GetNoteInfo(ctx.DB, noteRowID)
}

// viewNoteJSON prints a note as a JSON object, or its body as a JSON string if
// contentOnly is set
func viewNoteJSON(ctx context.DnoteCtx, w io.Writer, noteRowIDArg string, contentOnly bool) error {
	info, err := getNote(ctx, noteRowIDArg)
	if err != nil {
		return err
	}

	if contentOnly {
		return output.JSON(w, info.Content)
	}

	return output.JSON(w, output.NewNoteJSON(info))
}

func viewNote(ctx context.DnoteCtx, w io.Writer, noteRowIDArg string, contentOnly bool) error {
	info, err := getNote(ctx, noteRowIDArg)
	if err != nil {
		return err
	}

	if contentOnly {
		output.NoteContent(w, info)
	} else {
		output.NoteInfo(w, info)
	}

	return nil
}
