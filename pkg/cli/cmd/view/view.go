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
	"fmt"
	"io"
	"strconv"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/dnote/dnote/pkg/validate"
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

 * View a note or a book by uuid
 dnote view 5ab7d8bd-11da-42ed-af75-cf1db8f46f8b

 * List the 10 newest notes in a book added or edited since a time
 dnote view javascript --sort newest --limit 10 --since 2026-01-02T00:00:00Z

 * Browse books, notes, and search in a web browser
 dnote view --browser
 dnote view javascript --browser
 dnote view 12 --browser

 * List the notes in a book whose fields match
 dnote view tasks --where status=ready --where tags=bgp

 * List the fields in use in a book, with each value and how many notes have it
 dnote view tasks --fields

 * Print books, notes or a note as JSON
 dnote view --json
 dnote view javascript --json
 dnote view 12 --json
 `

var nameOnly bool
var contentOnly bool
var jsonOutput bool
var browser bool
var fieldsFlag bool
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
		Use:     "view <book name or uuid?> <note index?>",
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
	f.BoolVarP(&fieldsFlag, "fields", "", false, "list the fields in use, with each value and how many notes have it, in all books or in a book")
	listFlags.Register(cmd, listflags.SortOldest, listflags.SortNewest)

	return cmd
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		out := color.Output

		if browser && (jsonOutput || contentOnly || nameOnly || fieldsFlag || listFlags.Changed()) {
			return infra.Usagef("--browser can't be used with --json, --content-only, --name-only, --fields, --limit, --since, --sort, or --where")
		}
		if fieldsFlag && (contentOnly || nameOnly || listFlags.ChangedOrder()) {
			return infra.Usagef("--fields can only be used with --where and --json")
		}

		// r is the zero value, with no kind, when there are no arguments.
		var r resource
		if len(args) > 0 {
			var err error
			if r, err = parseArgs(ctx, args); err != nil {
				return err
			}
		}

		if fieldsFlag {
			if len(args) > 0 && r.kind != resourceBook {
				return infra.Usagef("--fields lists the fields of all books or of one book")
			}

			opts, err := listFlags.Parse()
			if err != nil {
				return err
			}

			return showFields(ctx, out, r.bookLabel, opts.Where)
		}

		if listFlags.Changed() && r.kind != resourceBook {
			return infra.Usagef("--limit, --since, --sort, and --where are only valid when listing notes in a book")
		}

		if nameOnly && len(args) > 0 {
			return infra.Usagef("--name-only flag is only valid when viewing books")
		}

		if len(args) == 0 {
			return showBooks(ctx, out)
		}

		switch r.kind {
		case resourceNote:
			return showNote(ctx, out, r.noteRowID)
		case resourceBook:
			opts, err := listFlags.Parse()
			if err != nil {
				return err
			}

			return showNotes(ctx, out, r.bookLabel, opts)
		}

		return fmt.Errorf("unknown resource kind %d", r.kind)
	}
}

// parseArgs returns the resource that the arguments refer to.
func parseArgs(ctx context.DnoteCtx, args []string) (resource, error) {
	switch {
	case len(args) == 2:
		return parseNoteRowID(args[1])
	case utils.IsNumber(args[0]):
		return parseNoteRowID(args[0])
	case validate.IsUUID(args[0]):
		return findByUUID(ctx, args[0])
	default:
		return newBookResource(args[0]), nil
	}
}

func parseNoteRowID(s string) (resource, error) {
	rowID, err := strconv.Atoi(s)
	if err != nil {
		return resource{}, fmt.Errorf("invalid rowid: %w", err)
	}

	return newNoteResource(rowID), nil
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
func showNote(ctx context.DnoteCtx, w io.Writer, noteRowID int) error {
	if browser {
		return browse(ctx, w, noteRowID)
	}
	if jsonOutput {
		return viewNoteJSON(ctx, w, noteRowID, contentOnly)
	}

	return viewNote(ctx, w, noteRowID, contentOnly)
}
