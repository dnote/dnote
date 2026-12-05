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

package add

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/cli/ui"
	"github.com/dnote/dnote/pkg/cli/upgrade"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/dnote/dnote/pkg/cli/validate"
	"github.com/dnote/dnote/pkg/fields"
	"github.com/spf13/cobra"
)

var contentFlag string
var jsonOutput bool
var setFlags []string
var addFlags []string

var example = `
 * Open an editor to write content
 dnote add git

 * Skip the editor by providing content directly
 dnote add git -c "time is a part of the commit hash"

 * Send stdin content to a note
 echo "a branch is just a pointer to a commit" | dnote add git

 * Add a note with fields
 dnote add tasks -c "fix the peer loop" --set status=inbox --set priority=p1 --add tags=bgp

 * Print the added note as JSON
 dnote add git -c "time is a part of the commit hash" --json
 # or
 dnote add git << EOF
 pull is fetch with a merge
 EOF`

func preRun(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return infra.Usagef("Incorrect number of argument")
	}

	return nil
}

// NewCmd returns a new add command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "add <book>",
		Short:   "Add a new note",
		Aliases: []string{"a", "n", "new"},
		Example: example,
		PreRunE: preRun,
		RunE:    newRun(ctx),
	}

	f := cmd.Flags()
	f.StringVarP(&contentFlag, "content", "c", "", "The new content for the note")
	f.BoolVarP(&jsonOutput, "json", "", false, "print the added note as JSON")
	f.StringArrayVar(&setFlags, "set", nil, "set a field, as key=value (repeatable)")
	f.StringArrayVar(&addFlags, "add", nil, "add an item to a list field, as key=value (repeatable)")

	return cmd
}

func getContent(ctx context.DnoteCtx) (string, error) {
	if contentFlag != "" {
		return contentFlag, nil
	}

	// Without a terminal, nobody can use an editor, so read piped content
	if !ui.IsInteractive() {
		return ui.ReadPipedInput(`pass the content with -c or pipe it in`)
	}

	fpath, err := ui.GetTmpContentPath(ctx)
	if err != nil {
		return "", fmt.Errorf("getting temporarily content file path: %w", err)
	}

	c, err := ui.GetEditorInput(ctx, fpath)
	if err != nil {
		return "", fmt.Errorf("Failed to get editor input: %w", err)
	}

	return c, nil
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		bookName := args[0]
		if err := validate.BookName(bookName); err != nil {
			return fmt.Errorf("invalid book name: %w", err)
		}

		// Check the fields before asking for content, so that a mistake
		// doesn't cost the content typed in an editor.
		patch, err := fields.PatchFlags{Set: setFlags, Add: addFlags}.Patch()
		if err != nil {
			return infra.Usagef("%s", err)
		}
		noteFields, err := fields.ApplyStrict(fields.Fields{}, patch)
		if err != nil {
			return fmt.Errorf("invalid fields: %w", err)
		}

		content, err := getContent(ctx)
		if err != nil {
			return fmt.Errorf("getting content: %w", err)
		}
		if content == "" {
			return errors.New("Empty content")
		}

		ts := time.Now().UnixNano()
		noteRowID, err := writeNote(ctx, bookName, content, ts, noteFields)
		if err != nil {
			return fmt.Errorf("Failed to write note: %w", err)
		}

		log.Successf("added to %s\n", bookName)

		db := ctx.DB
		info, err := database.GetNoteInfo(db, noteRowID)
		if err != nil {
			return err
		}

		if jsonOutput {
			if err := output.JSON(os.Stdout, output.NewNoteJSON(info)); err != nil {
				return err
			}
		} else {
			output.NoteInfo(os.Stdout, info)
		}

		if err := upgrade.Check(ctx); err != nil {
			log.Error(fmt.Errorf("automatically checking updates: %w", err).Error())
		}

		return nil
	}
}

func writeNote(ctx context.DnoteCtx, bookLabel string, content string, ts int64, noteFields fields.Fields) (int, error) {
	tx, err := ctx.DB.Begin()
	if err != nil {
		return 0, fmt.Errorf("beginning a transaction: %w", err)
	}

	var bookUUID string
	err = tx.QueryRow("SELECT uuid FROM books WHERE label = ?", bookLabel).Scan(&bookUUID)
	if err == sql.ErrNoRows {
		bookUUID, err = utils.GenerateUUID()
		if err != nil {
			return 0, fmt.Errorf("generating uuid: %w", err)
		}

		b := database.NewBook(bookUUID, bookLabel, 0, false, true)
		err = b.Insert(tx)
		if err != nil {
			tx.Rollback()
			return 0, fmt.Errorf("creating the book: %w", err)
		}
	} else if err != nil {
		return 0, fmt.Errorf("finding the book: %w", err)
	}

	noteUUID, err := utils.GenerateUUID()
	if err != nil {
		return 0, fmt.Errorf("generating uuid: %w", err)
	}

	n := database.NewNote(noteUUID, bookUUID, content, ts, 0, 0, false, true)
	n.Fields = noteFields.String()

	err = n.Insert(tx)
	if err != nil {
		tx.Rollback()
		return 0, fmt.Errorf("creating the note: %w", err)
	}

	var noteRowID int
	err = tx.QueryRow(`SELECT notes.rowid
			FROM notes
			WHERE notes.uuid = ?`, noteUUID).
		Scan(&noteRowID)
	if err != nil {
		tx.Rollback()
		return noteRowID, fmt.Errorf("getting the note rowid: %w", err)
	}

	err = tx.Commit()
	if err != nil {
		tx.Rollback()
		return noteRowID, fmt.Errorf("committing a transaction: %w", err)
	}

	return noteRowID, nil
}
