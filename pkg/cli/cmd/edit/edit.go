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
	"fmt"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/dnote/dnote/pkg/fields"
	"github.com/spf13/cobra"
)

var contentFlag string
var bookFlag string
var nameFlag string
var jsonOutput bool
var appendFlag bool
var setFlags []string
var unsetFlags []string
var addFlags []string
var removeFlags []string

// patchFlags returns the field flags as given.
func patchFlags() fields.PatchFlags {
	return fields.PatchFlags{Set: setFlags, Unset: unsetFlags, Add: addFlags, Remove: removeFlags}
}

var example = `
  * Edit a note by id
  dnote edit 3

  * Edit a note without launching an editor
  dnote edit 3 -c "new content"

  * Add a line to the end of a note
  dnote edit 3 --append -c "another line"

  * Move a note to another book
  dnote edit 3 -b javascript

  * Change the fields of a note
  dnote edit 3 --set status=ready --unset owner --add tags=bgp --remove tags=old

  * Rename a book
  dnote edit javascript

  * Rename a book without launching an editor
  dnote edit javascript -n js

  * Print the edited note or book as JSON
  dnote edit 3 -c "new content" --json
`

// NewCmd returns a new edit command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "edit <note id|book name>",
		Short:   "Edit a note or a book",
		Aliases: []string{"e"},
		Example: example,
		PreRunE: preRun,
		RunE:    newRun(ctx),
	}

	f := cmd.Flags()
	f.StringVarP(&contentFlag, "content", "c", "", "a new content for the note")
	f.StringVarP(&bookFlag, "book", "b", "", "the name of the book to move the note to")
	f.StringVarP(&nameFlag, "name", "n", "", "a new name for a book")
	f.BoolVarP(&jsonOutput, "json", "", false, "print the edited note or book as JSON")
	f.BoolVarP(&appendFlag, "append", "", false, "add the content to the end of the note on a new line")
	f.StringArrayVar(&setFlags, "set", nil, "set a field, as key=value (repeatable)")
	f.StringArrayVar(&unsetFlags, "unset", nil, "remove a field (repeatable)")
	f.StringArrayVar(&addFlags, "add", nil, "add an item to a list field, as key=value (repeatable)")
	f.StringArrayVar(&removeFlags, "remove", nil, "remove an item from a list field, as key=value (repeatable)")

	return cmd
}

func preRun(cmd *cobra.Command, args []string) error {
	if len(args) != 1 && len(args) != 2 {
		return infra.Usagef("Incorrect number of argument")
	}
	if appendFlag && cmd.Flags().Changed("content") && strings.TrimSpace(contentFlag) == "" {
		return infra.Usagef("--content can't be empty with --append")
	}

	return nil
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		// DEPRECATED: Remove in 1.0.0
		if len(args) == 2 {
			log.Message(log.ColorYellow.Sprintf("DEPRECATED: you no longer need to pass book name to the edit command. e.g. `dnote edit 123`.\n\n"))

			target := args[1]

			if err := runNote(ctx, target); err != nil {
				return fmt.Errorf("editing note: %w", err)
			}

			return nil
		}

		target := args[0]

		if utils.IsNumber(target) {
			if err := runNote(ctx, target); err != nil {
				return fmt.Errorf("editing note: %w", err)
			}
		} else {
			if err := runBook(ctx, target); err != nil {
				return fmt.Errorf("editing book: %w", err)
			}
		}

		return nil
	}
}
