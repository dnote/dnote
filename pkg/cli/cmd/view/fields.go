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

package view

import (
	"fmt"
	"io"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/fields"
)

// fieldValueCount is a value of a field and the number of notes with it.
type fieldValueCount struct {
	key   string
	value string
	count int
}

// queryFieldValues returns every field value in use with its note count, in
// the book, or in all books if bookLabel is empty, among the notes matching
// where. Keys are sorted, and the values of a key by count, most used first.
func queryFieldValues(ctx context.DnoteCtx, bookLabel string, where []fields.Condition) ([]fieldValueCount, error) {
	db := ctx.DB

	query := `SELECT v.key, v.value, count(DISTINCT notes.rowid)
		FROM note_field_values v
		INNER JOIN notes ON notes.rowid = v.note_rowid
		INNER JOIN books ON books.uuid = notes.book_uuid
		WHERE notes.deleted = false`
	var args []any

	if bookLabel != "" {
		if _, err := database.GetBookUUID(db, bookLabel); err != nil {
			return nil, err
		}

		query += " AND books.label = ?"
		args = append(args, bookLabel)
	}

	if len(where) > 0 {
		cond, condArgs := fields.SQL(where, "note_field_values", "note_rowid", "notes.rowid")
		query += " AND " + cond
		args = append(args, condArgs...)
	}

	query += " GROUP BY v.key, v.value ORDER BY v.key ASC, count(DISTINCT notes.rowid) DESC, v.value ASC"

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying field values: %w", err)
	}
	defer rows.Close()

	ret := []fieldValueCount{}
	for rows.Next() {
		var c fieldValueCount
		if err := rows.Scan(&c.key, &c.value, &c.count); err != nil {
			return nil, fmt.Errorf("scanning a field value: %w", err)
		}
		ret = append(ret, c)
	}

	return ret, rows.Err()
}

// showFields prints the field values in use, as JSON with --json.
func showFields(ctx context.DnoteCtx, w io.Writer, bookLabel string, where []fields.Condition) error {
	counts, err := queryFieldValues(ctx, bookLabel, where)
	if err != nil {
		return err
	}

	if jsonOutput {
		ret := map[string]map[string]int{}
		for _, c := range counts {
			if ret[c.key] == nil {
				ret[c.key] = map[string]int{}
			}
			ret[c.key][c.value] = c.count
		}

		return output.JSON(w, ret)
	}

	var line []string
	for i, c := range counts {
		line = append(line, fmt.Sprintf("%s %s", c.value, log.ColorYellow.Sprintf("(%d)", c.count)))

		if i == len(counts)-1 || counts[i+1].key != c.key {
			fmt.Fprintf(w, "%s: %s\n", c.key, strings.Join(line, ", "))
			line = nil
		}
	}

	return nil
}
