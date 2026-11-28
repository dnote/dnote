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
	"database/sql"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
)

var example = `
	# find notes by a keyword
	dnote find rpoplpush

	# find notes by multiple keywords
	dnote find "building a heap"

	# find notes within a book
	dnote find "merge sort" -b algorithm

	# print matching notes as JSON
	dnote find "merge sort" --json
	`

var bookName string
var jsonOutput bool

func preRun(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return infra.Usagef("Incorrect number of argument")
	}

	return nil
}

// NewCmd returns a new remove command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "find",
		Short:   "Find notes by keywords",
		Aliases: []string{"f"},
		Example: example,
		PreRunE: preRun,
		RunE:    newRun(ctx),
	}

	f := cmd.Flags()
	f.StringVarP(&bookName, "book", "b", "", "book name to find notes in")
	f.BoolVarP(&jsonOutput, "json", "", false, "print the output as JSON")

	return cmd
}

// noteInfo is an information about the note to be printed on screen
// result is a note matching the search query
type result struct {
	database.NoteInfo
	// Snippet is the FTS snippet with highlight markers
	Snippet string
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
	var args []interface{}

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
				return "", errors.Wrap(err, "building string")
			}
		}
	}

	return fmt.Sprintf(format.String(), args...), nil
}

// escapePhrase escapes the user-supplied FTS keywords by wrapping each term around
// double quotations so that they are treated as 'strings' as defined by SQLite FTS5.
func escapePhrase(s string) (string, error) {
	var b strings.Builder

	terms := strings.Fields(s)

	for idx, term := range terms {
		if _, err := b.WriteString(fmt.Sprintf("\"%s\"", term)); err != nil {
			return "", errors.Wrap(err, "writing string to builder")
		}

		if idx != len(terms)-1 {
			if err := b.WriteByte(' '); err != nil {
				return "", errors.Wrap(err, "writing space to builder")
			}
		}
	}

	return b.String(), nil
}

func doQuery(ctx context.DnoteCtx, query, bookName string) (*sql.Rows, error) {
	db := ctx.DB

	sql := `SELECT
		notes.rowid,
		books.label AS book_label,
		notes.uuid,
		notes.body,
		notes.added_on,
		notes.edited_on,
		snippet(note_fts, 0, '<dnotehl>', '</dnotehl>', '...', 28)
	FROM note_fts
	INNER JOIN notes ON notes.rowid = note_fts.rowid
	INNER JOIN books ON notes.book_uuid = books.uuid
	WHERE note_fts MATCH ?`
	args := []interface{}{query}

	if bookName != "" {
		sql = fmt.Sprintf("%s AND books.label = ?", sql)
		args = append(args, bookName)
	}

	rows, err := db.Query(sql, args...)

	return rows, err
}

func findNotes(ctx context.DnoteCtx, phrase, bookName string) ([]result, error) {
	query, err := escapePhrase(phrase)
	if err != nil {
		return nil, errors.Wrap(err, "escaping phrase")
	}

	rows, err := doQuery(ctx, query, bookName)
	if err != nil {
		return nil, errors.Wrap(err, "querying notes")
	}
	defer rows.Close()

	results := []result{}
	for rows.Next() {
		var r result
		err = rows.Scan(&r.RowID, &r.BookLabel, &r.UUID, &r.Content, &r.AddedOn, &r.EditedOn, &r.Snippet)
		if err != nil {
			return nil, errors.Wrap(err, "scanning a row")
		}

		results = append(results, r)
	}

	return results, rows.Err()
}

func printResults(results []result) error {
	for _, r := range results {
		body, err := formatFTSSnippet(r.Snippet)
		if err != nil {
			return errors.Wrap(err, "formatting a body")
		}

		bookLabel := log.ColorYellow.Sprintf("(%s)", r.BookLabel)
		rowid := log.ColorYellow.Sprintf("(%d)", r.RowID)

		log.Plainf("%s %s %s\n", bookLabel, rowid, body)
	}

	return nil
}

func printResultsJSON(w io.Writer, results []result) error {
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
		results, err := findNotes(ctx, args[0], bookName)
		if err != nil {
			return err
		}

		if jsonOutput {
			return printResultsJSON(os.Stdout, results)
		}

		return printResults(results)
	}
}
