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

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/fatih/color"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
)

var example = `
 * View all books
 dnote view

 * List notes in a book
 dnote view javascript

 * View a particular note in a book
 dnote view javascript 0

 * View a note by its uuid
 dnote view 5ab7d8bd-11da-42ed-af75-cf1db8f46f8b

 * Print books, notes or a note as JSON
 dnote view --json
 dnote view javascript --json
 dnote view 12 --json
 `

var nameOnly bool
var contentOnly bool
var jsonOutput bool

func preRun(cmd *cobra.Command, args []string) error {
	if len(args) > 2 {
		return infra.Usagef("Incorrect number of argument")
	}

	return nil
}

// NewCmd returns a new view command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "view <note id|book name|uuid?>",
		Aliases: []string{"v"},
		Short:   "List books, notes or view a content",
		Example: example,
		RunE:    newRun(ctx),
		PreRunE: preRun,
	}

	f := cmd.Flags()
	f.BoolVarP(&nameOnly, "name-only", "", false, "print book names only")
	f.BoolVarP(&contentOnly, "content-only", "", false, "print the note content only")
	f.BoolVarP(&jsonOutput, "json", "", false, "print the output as JSON")

	return cmd
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		out := color.Output

		if len(args) == 0 {
			// List all books
			return showBooks(ctx, out)
		}

		if nameOnly {
			return infra.Usagef("--name-only flag is only valid when viewing books")
		}

		if len(args) == 1 {
			target, err := database.FindTarget(ctx.DB, args[0])
			if err != nil {
				return err
			}

			if target.Note != nil {
				return showNote(out, *target.Note)
			}

			return showNotes(ctx, out, *target.Book)
		} else if len(args) == 2 {
			// View a note in a book (book name + note id or uuid)
			note, err := database.FindNote(ctx.DB, args[1])
			if err != nil {
				return err
			}

			return showNote(out, note)
		}

		return errors.New("Incorrect number of arguments")
	}
}

// showBooks prints all books in the format chosen by the flags
func showBooks(ctx context.DnoteCtx, w io.Writer) error {
	if jsonOutput {
		return listBooksJSON(ctx, w, nameOnly)
	}

	return listBooks(ctx, w, nameOnly)
}

// showNotes prints the notes in a book in the format chosen by the flags
func showNotes(ctx context.DnoteCtx, w io.Writer, book database.BookInfo) error {
	if jsonOutput {
		return listNotesJSON(ctx, w, book)
	}

	return listNotes(ctx, w, book)
}

// showNote prints a single note in the format chosen by the flags
func showNote(w io.Writer, info database.NoteInfo) error {
	if jsonOutput {
		return viewNoteJSON(w, info, contentOnly)
	}

	viewNote(w, info, contentOnly)
	return nil
}
