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

package remove

import (
	"fmt"
	"os"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/cli/ui"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
)

var bookFlag string
var yesFlag bool
var jsonOutput bool

var example = `
  * Delete a note by id or uuid
  dnote delete 2
  dnote delete 5ab7d8bd-11da-42ed-af75-cf1db8f46f8b

  * Delete a book by name
  dnote delete js

  * Delete without confirming and print the removed note as JSON
  dnote delete 2 -y --json
`

// NewCmd returns a new remove command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "remove <note id|book name|uuid>",
		Short:   "Remove a note or a book",
		Aliases: []string{"rm", "d", "delete"},
		Example: example,
		PreRunE: preRun,
		RunE:    newRun(ctx),
	}

	f := cmd.Flags()
	f.StringVarP(&bookFlag, "book", "b", "", "The book name to delete")
	f.BoolVarP(&yesFlag, "yes", "y", false, "Assume yes to the prompts and run in non-interactive mode")
	f.BoolVarP(&jsonOutput, "json", "", false, "print the removed note or book as JSON")

	f.MarkDeprecated("book", "Pass the book name as an argument. e.g. `dnote rm book_name`")

	return cmd
}

func preRun(cmd *cobra.Command, args []string) error {
	if len(args) != 1 && len(args) != 2 {
		return infra.Usagef("Incorrect number of argument")
	}

	return nil
}

func maybeConfirm(message string, defaultValue bool) (bool, error) {
	if yesFlag {
		return true, nil
	}

	ok, err := ui.Confirm(message, defaultValue)
	if err == ui.ErrNoAnswer {
		return false, errors.New("no answer to the confirmation prompt; pass -y to remove without confirming")
	}

	return ok, err
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		// DEPRECATED: Remove in 1.0.0
		if bookFlag != "" {
			book, err := database.FindBook(ctx.DB, bookFlag)
			if err != nil {
				return err
			}

			if err := runBook(ctx, book); err != nil {
				return errors.Wrap(err, "removing the book")
			}

			return nil
		}

		// DEPRECATED: Remove in 1.0.0
		if len(args) == 2 {
			log.Message(log.ColorYellow.Sprintf("DEPRECATED: you no longer need to pass book name to the remove command. e.g. `dnote remove 123`.\n\n"))

			note, err := database.FindNote(ctx.DB, args[1])
			if err != nil {
				return err
			}

			if err := runNote(ctx, note); err != nil {
				return errors.Wrap(err, "removing the note")
			}

			return nil
		}

		target, err := database.FindTarget(ctx.DB, args[0])
		if err != nil {
			return err
		}

		if target.Note != nil {
			if err := runNote(ctx, *target.Note); err != nil {
				return errors.Wrap(err, "removing the note")
			}
		} else {
			if err := runBook(ctx, *target.Book); err != nil {
				return errors.Wrap(err, "removing the book")
			}
		}

		return nil
	}
}

func runNote(ctx context.DnoteCtx, noteInfo database.NoteInfo) error {
	db := ctx.DB

	if !jsonOutput {
		output.NoteInfo(os.Stdout, noteInfo)
	}

	ok, err := maybeConfirm("remove this note?", false)
	if err != nil {
		return errors.Wrap(err, "getting confirmation")
	}
	if !ok {
		log.Warnf("aborted by user\n")
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return errors.Wrap(err, "beginning a transaction")
	}

	if _, err = tx.Exec("UPDATE notes SET deleted = ?, dirty = ?, body = ? WHERE uuid = ?", true, true, "", noteInfo.UUID); err != nil {
		tx.Rollback()
		return errors.Wrap(err, "removing the note")
	}

	err = tx.Commit()
	if err != nil {
		tx.Rollback()
		return errors.Wrap(err, "comitting transaction")
	}

	log.Successf("removed from %s\n", noteInfo.BookLabel)
	if jsonOutput {
		return output.JSON(os.Stdout, output.NewNoteJSON(noteInfo))
	}

	return nil
}

func runBook(ctx context.DnoteCtx, book database.BookInfo) error {
	db := ctx.DB
	bookUUID, bookLabel := book.UUID, book.Name

	noteCount, err := database.CountBookNotes(db, bookUUID)
	if err != nil {
		return errors.Wrap(err, "counting notes")
	}

	ok, err := maybeConfirm(fmt.Sprintf("delete book '%s' and all its notes?", bookLabel), false)
	if err != nil {
		return errors.Wrap(err, "getting confirmation")
	}
	if !ok {
		log.Warnf("aborted by user\n")
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return errors.Wrap(err, "beginning a transaction")
	}

	if _, err = tx.Exec("UPDATE notes SET deleted = ?, dirty = ?, body = ? WHERE book_uuid = ?", true, true, "", bookUUID); err != nil {
		tx.Rollback()
		return errors.Wrap(err, "removing notes in the book")
	}

	// override the label with a random string
	uniqLabel, err := utils.GenerateUUID()
	if err != nil {
		return errors.Wrap(err, "generating uuid to override with")
	}

	if _, err = tx.Exec("UPDATE books SET deleted = ?, dirty = ?, label = ? WHERE uuid = ?", true, true, uniqLabel, bookUUID); err != nil {
		tx.Rollback()
		return errors.Wrap(err, "removing the book")
	}

	err = tx.Commit()
	if err != nil {
		tx.Rollback()
		return errors.Wrap(err, "committing transaction")
	}

	log.Success("removed book\n")
	if jsonOutput {
		return output.JSON(os.Stdout, output.BookJSON{UUID: bookUUID, Label: bookLabel, NoteCount: noteCount})
	}

	return nil
}
