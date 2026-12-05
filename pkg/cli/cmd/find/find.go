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

package find

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/cli/search"

	"github.com/spf13/cobra"
)

var example = `
	# find notes by a keyword
	dnote find rpoplpush

	# find notes by multiple keywords
	dnote find "building a heap"

	# find notes within a book
	dnote find "merge sort" -b algorithm

	# find the 5 newest matching notes added or edited since a time
	dnote find "merge sort" --sort newest --limit 5 --since 2026-01-02T00:00:00Z

	# find notes by keywords among notes whose fields match
	dnote find "peer" --where status=ready

	# list notes whose fields match, in all books, without keywords
	dnote find --where status=ready --where tags=bgp -b tasks

	# print matching notes as JSON
	dnote find "merge sort" --json
	`

var bookName string
var jsonOutput bool
var listFlags listflags.Flags

func preRun(cmd *cobra.Command, args []string) error {
	if len(args) > 1 || len(args) == 0 && len(listFlags.Where) == 0 {
		return infra.Usagef("Incorrect number of argument")
	}

	return nil
}

// NewCmd returns a new remove command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "find <keywords?>",
		Short:   "Find notes by keywords",
		Aliases: []string{"f"},
		Example: example,
		PreRunE: preRun,
		RunE:    newRun(ctx),
	}

	f := cmd.Flags()
	f.StringVarP(&bookName, "book", "b", "", "book name to find notes in")
	f.BoolVarP(&jsonOutput, "json", "", false, "print the output as JSON")
	listFlags.Register(cmd, listflags.SortRelevance, listflags.SortNewest, listflags.SortOldest)

	return cmd
}

// resultJSON is the JSON representation of a search result
type resultJSON struct {
	output.NoteJSON
	Snippet string `json:"snippet"`
}

// plainSnippet strips highlight markers and newlines from an FTS snippet
func plainSnippet(s string) string {
	s = strings.ReplaceAll(s, "<dnotehl>", "")
	s = strings.ReplaceAll(s, "</dnotehl>", "")

	return newLineReg.ReplaceAllString(s, " ")
}

// formatFTSSnippet turns the matched snippet from a full text search
// into a format suitable for CLI output
func formatFTSSnippet(s string) (string, error) {
	// first, strip all new lines
	body := newLineReg.ReplaceAllString(s, " ")

	var format, buf strings.Builder
	var args []any

	toks := tokenize(body)

	for _, tok := range toks {
		if tok.Kind == tokenKindHLBegin || tok.Kind == tokenKindEOL {
			format.WriteString("%s")
			args = append(args, buf.String())

			buf.Reset()
		} else if tok.Kind == tokenKindHLEnd {
			format.WriteString("%s")
			str := log.ColorYellow.Sprintf("%s", buf.String())
			args = append(args, str)

			buf.Reset()
		} else {
			if err := buf.WriteByte(tok.Value); err != nil {
				return "", fmt.Errorf("building string: %w", err)
			}
		}
	}

	return fmt.Sprintf(format.String(), args...), nil
}

func printResults(results []search.Result) error {
	for _, r := range results {
		body, err := formatFTSSnippet(r.Snippet)
		if err != nil {
			return fmt.Errorf("formatting a body: %w", err)
		}

		bookLabel := log.ColorYellow.Sprintf("(%s)", r.BookLabel)
		rowid := log.ColorYellow.Sprintf("(%d)", r.RowID)

		log.Plainf("%s %s %s\n", bookLabel, rowid, body)
	}

	return nil
}

func printResultsJSON(w io.Writer, results []search.Result) error {
	ret := []resultJSON{}
	for _, r := range results {
		ret = append(ret, resultJSON{
			NoteJSON: output.NewNoteJSON(r.NoteInfo),
			Snippet:  plainSnippet(r.Snippet),
		})
	}

	return output.JSON(w, ret)
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		opts, err := listFlags.Parse()
		if err != nil {
			return err
		}

		var results []search.Result
		if len(args) == 0 {
			results, err = search.FindByFields(ctx, bookName, opts)
		} else {
			results, err = search.Find(ctx, args[0], bookName, opts)
		}
		if err != nil {
			return err
		}

		if jsonOutput {
			return printResultsJSON(os.Stdout, results)
		}

		return printResults(results)
	}
}
