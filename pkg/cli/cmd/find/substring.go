/* Copyright 2026 Dnote Authors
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
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/pkg/errors"
)

// snippetRunes is the number of characters in a snippet built by buildSnippet
const snippetRunes = 40

// substringScripts are the scripts in which short terms match inside words
var substringScripts = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul,
	unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar,
}

// inSubstringScript reports whether s has a character in substringScripts
func inSubstringScript(s string) bool {
	for _, r := range s {
		if unicode.In(r, substringScripts...) {
			return true
		}
	}

	return false
}

// splitSubstringTerms separates the short terms that match inside words from
// the other terms
func splitSubstringTerms(phrase string) (short, rest []string) {
	for _, term := range strings.Fields(phrase) {
		if utf8.RuneCountInString(term) < minTrigramRunes && inSubstringScript(term) {
			short = append(short, term)
		} else {
			rest = append(rest, term)
		}
	}

	return short, rest
}

// containsAll reports whether s contains every term
func containsAll(s string, terms []string) bool {
	for _, term := range terms {
		if !strings.Contains(s, term) {
			return false
		}
	}

	return true
}

// scanNotes returns the notes whose body contains every term, oldest first,
// without snippets
func scanNotes(ctx context.DnoteCtx, terms []string, bookName string, since int64) ([]result, error) {
	query := `SELECT
		notes.rowid,
		books.label AS book_label,
		notes.uuid,
		notes.body,
		notes.added_on,
		notes.edited_on
	FROM notes
	INNER JOIN books ON notes.book_uuid = books.uuid
	WHERE notes.deleted = false`
	args := []interface{}{}

	for _, term := range terms {
		query += " AND instr(notes.body, ?) > 0"
		args = append(args, term)
	}

	if bookName != "" {
		query += " AND books.label = ?"
		args = append(args, bookName)
	}

	if since != 0 {
		query += " AND (notes.added_on >= ? OR notes.edited_on >= ?)"
		args = append(args, since, since)
	}

	query += " ORDER BY notes.rowid"

	rows, err := ctx.DB.Query(query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "querying notes")
	}
	defer rows.Close()

	results := []result{}
	for rows.Next() {
		var r result
		if err := rows.Scan(&r.RowID, &r.BookLabel, &r.UUID, &r.Content, &r.AddedOn, &r.EditedOn); err != nil {
			return nil, errors.Wrap(err, "scanning a row")
		}

		results = append(results, r)
	}

	return results, rows.Err()
}

// buildSnippet returns the part of the body around the first match, with
// every match wrapped in highlight markers
func buildSnippet(body string, terms []string) string {
	// mark the bytes that are part of a match
	marked := make([]bool, len(body))
	first := len(body)
	for _, term := range terms {
		if term == "" {
			continue
		}

		for off := 0; off < len(body); {
			idx := strings.Index(body[off:], term)
			if idx == -1 {
				break
			}

			pos := off + idx
			for j := pos; j < pos+len(term); j++ {
				marked[j] = true
			}
			first = min(first, pos)

			// step one character so that overlapping matches are found
			_, size := utf8.DecodeRuneInString(body[pos:])
			off = pos + size
		}
	}
	if first == len(body) {
		first = 0
	}

	// take snippetRunes characters, starting a quarter of them before the
	// first match
	start := first
	for n := 0; n < snippetRunes/4 && start > 0; n++ {
		_, size := utf8.DecodeLastRuneInString(body[:start])
		start -= size
	}
	end, count := start, 0
	for ; count < snippetRunes && end < len(body); count++ {
		_, size := utf8.DecodeRuneInString(body[end:])
		end += size
	}
	for ; count < snippetRunes && start > 0; count++ {
		_, size := utf8.DecodeLastRuneInString(body[:start])
		start -= size
	}

	var b strings.Builder
	if start > 0 {
		b.WriteString("...")
	}
	for i := start; i < end; {
		_, size := utf8.DecodeRuneInString(body[i:])
		if marked[i] && (i == start || !marked[i-1]) {
			b.WriteString("<dnotehl>")
		}
		b.WriteString(body[i : i+size])
		if marked[i] && (i+size == end || !marked[i+size]) {
			b.WriteString("</dnotehl>")
		}
		i += size
	}
	if end < len(body) {
		b.WriteString("...")
	}

	return b.String()
}
