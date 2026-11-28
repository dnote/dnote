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
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/listflags"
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

	# find the 5 newest matching notes added or edited since a time
	dnote find "merge sort" --sort newest --limit 5 --since 2026-01-02T00:00:00Z

	# print matching notes as JSON
	dnote find "merge sort" --json
	`

var bookName string
var jsonOutput bool
var listFlags listflags.Flags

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
	listFlags.Register(cmd, listflags.SortRelevance, listflags.SortNewest, listflags.SortOldest)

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

// minTrigramRunes is the shortest term the trigram index can match
const minTrigramRunes = 3

// doQuery runs a full text search against the given FTS table, ranking the
// best matches first
func doQuery(ctx context.DnoteCtx, table, query, bookName string, since int64) (*sql.Rows, error) {
	db := ctx.DB

	sql := fmt.Sprintf(`SELECT
		notes.rowid,
		books.label AS book_label,
		notes.uuid,
		notes.body,
		notes.added_on,
		notes.edited_on,
		snippet(%[1]s, 0, '<dnotehl>', '</dnotehl>', '...', 28)
	FROM %[1]s
	INNER JOIN notes ON notes.rowid = %[1]s.rowid
	INNER JOIN books ON notes.book_uuid = books.uuid
	WHERE %[1]s MATCH ?`, table)
	args := []interface{}{query}

	if bookName != "" {
		sql = fmt.Sprintf("%s AND books.label = ?", sql)
		args = append(args, bookName)
	}

	if since != 0 {
		sql = fmt.Sprintf("%s AND (notes.added_on >= ? OR notes.edited_on >= ?)", sql)
		args = append(args, since, since)
	}

	sql = fmt.Sprintf("%s ORDER BY %s.rank", sql, table)

	rows, err := db.Query(sql, args...)

	return rows, err
}

// queryTable returns the notes matching the query in the given FTS table,
// skipping the notes whose rowid is in seen
func queryTable(ctx context.DnoteCtx, table, query, bookName string, since int64, seen map[int]bool) ([]result, error) {
	rows, err := doQuery(ctx, table, query, bookName, since)
	if err != nil {
		return nil, errors.Wrapf(err, "querying %s", table)
	}
	defer rows.Close()

	results := []result{}
	for rows.Next() {
		var r result
		err = rows.Scan(&r.RowID, &r.BookLabel, &r.UUID, &r.Content, &r.AddedOn, &r.EditedOn, &r.Snippet)
		if err != nil {
			return nil, errors.Wrap(err, "scanning a row")
		}

		if seen[r.RowID] {
			continue
		}
		seen[r.RowID] = true

		results = append(results, r)
	}

	return results, rows.Err()
}

// canMatchPartially reports whether every term in the phrase is long enough
// for the trigram index. The index ignores shorter terms.
func canMatchPartially(phrase string) bool {
	terms := strings.Fields(phrase)
	if len(terms) == 0 {
		return false
	}

	for _, term := range terms {
		if utf8.RuneCountInString(term) < minTrigramRunes {
			return false
		}
	}

	return true
}

// findNotes finds the notes matching the phrase, ordered and limited by opts
func findNotes(ctx context.DnoteCtx, phrase, bookName string, opts listflags.Options) ([]result, error) {
	short, rest := splitSubstringTerms(phrase)

	results, err := matchNotes(ctx, short, rest, bookName, opts.Since)
	if err != nil {
		return nil, err
	}

	switch opts.Sort {
	case listflags.SortNewest:
		sort.SliceStable(results, func(i, j int) bool { return results[i].AddedOn > results[j].AddedOn })
	case listflags.SortOldest:
		sort.SliceStable(results, func(i, j int) bool { return results[i].AddedOn < results[j].AddedOn })
	}

	if opts.Limit > 0 && len(results) > opts.Limit {
		results = results[:opts.Limit]
	}

	// scanned notes have no snippet yet
	if len(rest) == 0 {
		for i := range results {
			results[i].Snippet = buildSnippet(results[i].Content, short)
		}
	}

	return results, nil
}

// matchNotes finds the notes containing every short term and matching the
// rest of the terms
func matchNotes(ctx context.DnoteCtx, short, rest []string, bookName string, since int64) ([]result, error) {
	if len(rest) == 0 {
		return scanNotes(ctx, short, bookName, since)
	}

	results, err := searchIndex(ctx, strings.Join(rest, " "), bookName, since)
	if err != nil || len(short) == 0 {
		return results, err
	}

	ret := []result{}
	for _, r := range results {
		if containsAll(r.Content, short) {
			ret = append(ret, r)
		}
	}

	return ret, nil
}

// searchIndex finds the notes matching the phrase using the FTS indexes.
// Notes matching whole words come first, followed by notes matching only
// part of a word.
func searchIndex(ctx context.DnoteCtx, phrase, bookName string, since int64) ([]result, error) {
	query, err := escapePhrase(phrase)
	if err != nil {
		return nil, errors.Wrap(err, "escaping phrase")
	}

	seen := map[int]bool{}

	results, err := queryTable(ctx, "note_fts", query, bookName, since, seen)
	if err != nil {
		return nil, err
	}

	if !canMatchPartially(phrase) {
		return results, nil
	}

	partial, err := queryTable(ctx, "note_trigram", query, bookName, since, seen)
	if err != nil {
		return nil, err
	}

	return append(results, partial...), nil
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
		opts, err := listFlags.Parse()
		if err != nil {
			return err
		}

		results, err := findNotes(ctx, args[0], bookName, opts)
		if err != nil {
			return err
		}

		if jsonOutput {
			return printResultsJSON(os.Stdout, results)
		}

		return printResults(results)
	}
}
