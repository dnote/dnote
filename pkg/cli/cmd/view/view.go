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
	"errors"
	"io"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

var example = `
 * View all books
 dnote view

 * List notes in a book
 dnote view javascript

 * View a particular note in a book
 dnote view javascript 0

 * List the 10 newest notes in a book added or edited since a time
 dnote view javascript --sort newest --limit 10 --since 2026-01-02T00:00:00Z

 * Browse books, notes, and search in a web browser
 dnote view --browser
 dnote view javascript --browser
 dnote view 12 --browser

 * Print books, notes or a note as JSON
 dnote view --json
 dnote view javascript --json
 dnote view 12 --json
 `

var nameOnly bool
var contentOnly bool
var jsonOutput bool
var browser bool
var listFlags listflags.Flags

func preRun(cmd *cobra.Command, args []string) error {
	if len(args) > 2 {
		return infra.Usagef("Incorrect number of argument")
	}

	return nil
}

// NewCmd returns a new view command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "view <book name?> <note index?>",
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
	f.BoolVarP(&browser, "browser", "", false, "open books, notes, or a note in a web browser")
	listFlags.Register(cmd, listflags.SortOldest, listflags.SortNewest)

	return cmd
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		out := color.Output

		listsNotes := len(args) == 1 && !utils.IsNumber(args[0])
		if listflags.Changed(cmd) && !listsNotes {
			return infra.Usagef("--limit, --since, and --sort are only valid when listing notes in a book")
		}

		if browser && (jsonOutput || contentOnly || nameOnly || listflags.Changed(cmd)) {
			return infra.Usagef("--browser can't be used with --json, --content-only, --name-only, --limit, --since, or --sort")
		}

		if len(args) == 0 {
			// List all books
			return showBooks(ctx, out)
		}

		if nameOnly {
			return infra.Usagef("--name-only flag is only valid when viewing books")
		}

		if len(args) == 1 {
			if utils.IsNumber(args[0]) {
				// View a note by index
				return showNote(ctx, out, args[0])
			}

			// List notes in a book
			opts, err := listFlags.Parse()
			if err != nil {
				return err
			}

			return showNotes(ctx, out, args[0], opts)
		} else if len(args) == 2 {
			// View a note in a book (book name + note index)
			return showNote(ctx, out, args[1])
		}

		return errors.New("Incorrect number of arguments")
	}
}

// showBooks prints all books in the format chosen by the flags
func showBooks(ctx context.DnoteCtx, w io.Writer) error {
	if browser {
		return browseBooks(ctx, w)
	}
	if jsonOutput {
		return listBooksJSON(ctx, w, nameOnly)
	}

	return listBooks(ctx, w, nameOnly)
}

// showNotes prints the notes in a book in the format chosen by the flags
func showNotes(ctx context.DnoteCtx, w io.Writer, bookName string, opts listflags.Options) error {
	if browser {
		return browseBook(ctx, w, bookName)
	}
	if jsonOutput {
		return listNotesJSON(ctx, w, bookName, opts)
	}

	return listNotes(ctx, w, bookName, opts)
}

// showNote prints a single note in the format chosen by the flags
func showNote(ctx context.DnoteCtx, w io.Writer, noteRowIDArg string) error {
	if browser {
		return browse(ctx, w, noteRowIDArg)
	}
	if jsonOutput {
		return viewNoteJSON(ctx, w, noteRowIDArg, contentOnly)
	}

	return viewNote(ctx, w, noteRowIDArg, contentOnly)
}
