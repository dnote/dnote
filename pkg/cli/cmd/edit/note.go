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

package edit

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/cli/ui"
)

func validateRunNoteFlags() error {
	if nameFlag != "" {
		return infra.Usagef("--name is invalid for editing a book")
	}

	return nil
}

// appendBody adds text to the end of body on a new line.
func appendBody(body, text string) string {
	if body == "" || strings.HasSuffix(body, "\n") {
		return body + text
	}

	return body + "\n" + text
}

func waitEditorNoteContent(ctx context.DnoteCtx, note database.Note) (string, error) {
	fpath, err := ui.GetTmpContentPath(ctx)
	if err != nil {
		return "", fmt.Errorf("getting temporarily content file path: %w", err)
	}

	if err := os.WriteFile(fpath, []byte(note.Body), 0644); err != nil {
		return "", fmt.Errorf("preparing tmp content file: %w", err)
	}

	c, err := ui.GetEditorInput(ctx, fpath)
	if err != nil {
		return "", fmt.Errorf("getting editor input: %w", err)
	}

	return c, nil
}

func getContent(ctx context.DnoteCtx, note database.Note) (string, error) {
	if contentFlag != "" {
		return contentFlag, nil
	}

	// Without a terminal, nobody can use an editor, so read piped content
	if !ui.IsInteractive() {
		return ui.ReadPipedInput(`pass the content with -c or pipe it in`)
	}

	c, err := waitEditorNoteContent(ctx, note)
	if err != nil {
		return "", fmt.Errorf("getting content from editor: %w", err)
	}

	return c, nil
}

func changeContent(ctx context.DnoteCtx, tx *database.DB, note database.Note, content string) error {
	if note.Body == content {
		return errors.New("Nothing changed")
	}

	if err := database.UpdateNoteContent(tx, ctx.Clock, note.RowID, content); err != nil {
		return fmt.Errorf("updating the note: %w", err)
	}

	return nil
}

func moveBook(ctx context.DnoteCtx, tx *database.DB, note database.Note, bookName string) error {
	targetBookUUID, err := database.GetBookUUID(tx, bookName)
	if err != nil {
		return fmt.Errorf("finding book uuid: %w", err)
	}

	if note.BookUUID == targetBookUUID {
		return errors.New("book has not changed")
	}

	if err := database.UpdateNoteBook(tx, ctx.Clock, note.RowID, targetBookUUID); err != nil {
		return fmt.Errorf("moving book: %w", err)
	}

	return nil
}

func updateNote(ctx context.DnoteCtx, tx *database.DB, note database.Note, bookName, content string) error {
	if bookName != "" {
		if err := moveBook(ctx, tx, note, bookName); err != nil {
			return fmt.Errorf("moving book: %w", err)
		}
	}
	if content != "" {
		if err := changeContent(ctx, tx, note, content); err != nil {
			return fmt.Errorf("changing content: %w", err)
		}
	}

	return nil
}

func runNote(ctx context.DnoteCtx, rowIDArg string) error {
	err := validateRunNoteFlags()
	if err != nil {
		return fmt.Errorf("validating flags.: %w", err)
	}

	rowID, err := strconv.Atoi(rowIDArg)
	if err != nil {
		return fmt.Errorf("invalid rowid: %w", err)
	}

	pf := patchFlags()
	patch, err := pf.Patch()
	if err != nil {
		return infra.Usagef("%s", err)
	}
	changesFields := !pf.IsEmpty()

	db := ctx.DB
	note, err := database.GetActiveNote(db, rowID)
	if err == sql.ErrNoRows {
		return database.NotFoundf("note %d not found", rowID)
	} else if err != nil {
		return fmt.Errorf("querying the book: %w", err)
	}

	content := contentFlag

	// If no flag was provided, launch an editor to get the content
	if contentFlag == "" && (appendFlag || bookFlag == "" && !changesFields) {
		editorNote := note
		if appendFlag {
			editorNote.Body = ""
		}

		c, err := getContent(ctx, editorNote)
		if err != nil {
			return fmt.Errorf("getting content from editor: %w", err)
		}

		content = c
	}
	if appendFlag && strings.TrimSpace(content) == "" {
		return errors.New("Nothing to append")
	}

	tx, err := ctx.DB.Begin()
	if err != nil {
		return fmt.Errorf("beginning a transaction: %w", err)
	}

	if appendFlag {
		// Read the note again under the write lock so concurrent appends are not lost
		note, err = database.GetActiveNote(tx, rowID)
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("querying the note: %w", err)
		}

		content = appendBody(note.Body, content)
	}

	err = updateNote(ctx, tx, note, bookFlag, content)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("updating note fields: %w", err)
	}

	if changesFields {
		if err := database.UpdateNoteFields(tx, ctx.Clock, rowID, patch); err != nil {
			tx.Rollback()
			return fmt.Errorf("changing fields: %w", err)
		}
	}

	noteInfo, err := database.GetNoteInfo(tx, rowID)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("getting note info: %w", err)
	}

	err = tx.Commit()
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("committing a transaction: %w", err)
	}

	log.Success("edited the note\n")
	if jsonOutput {
		return output.JSON(os.Stdout, output.NewNoteJSON(noteInfo))
	}
	output.NoteInfo(os.Stdout, noteInfo)

	return nil
}
