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

// Package search finds notes with full text search.
package search

import (
	"database/sql"
	"fmt"
	"sort"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/fields"
	fts "github.com/dnote/dnote/pkg/search"
)

// Result is a note matching the search query.
type Result struct {
	database.NoteInfo
	// Snippet is the FTS snippet with highlight markers
	Snippet string
}

// doQuery runs a full text search against the given FTS table, ranking the
// best matches first
func doQuery(ctx context.DnoteCtx, table, query, bookName string, since int64, where []fields.Condition) (*sql.Rows, error) {
	db := ctx.DB

	sql := fmt.Sprintf(`SELECT
		notes.rowid,
		books.label AS book_label,
		notes.uuid,
		notes.body,
		notes.added_on,
		notes.edited_on,
		notes.fields,
		snippet(%[1]s, 0, '<dnotehl>', '</dnotehl>', '...', 28)
	FROM %[1]s
	INNER JOIN notes ON notes.rowid = %[1]s.rowid
	INNER JOIN books ON notes.book_uuid = books.uuid
	WHERE %[1]s MATCH ?`, table)
	args := []any{query}

	if bookName != "" {
		sql = fmt.Sprintf("%s AND books.label = ?", sql)
		args = append(args, bookName)
	}

	if since != 0 {
		sql = fmt.Sprintf("%s AND (notes.added_on >= ? OR notes.edited_on >= ?)", sql)
		args = append(args, since, since)
	}

	if len(where) > 0 {
		cond, condArgs := fields.SQL(where, "note_field_values", "note_rowid", "notes.rowid")
		sql = fmt.Sprintf("%s AND %s", sql, cond)
		args = append(args, condArgs...)
	}

	sql = fmt.Sprintf("%s ORDER BY %s.rank", sql, table)

	rows, err := db.Query(sql, args...)

	return rows, err
}

// queryTable returns the notes matching the query in the given FTS table,
// skipping the notes whose rowid is in seen
func queryTable(ctx context.DnoteCtx, table, query, bookName string, since int64, where []fields.Condition, seen map[int]bool) ([]Result, error) {
	rows, err := doQuery(ctx, table, query, bookName, since, where)
	if err != nil {
		return nil, fmt.Errorf("querying %s: %w", table, err)
	}
	defer rows.Close()

	results := []Result{}
	for rows.Next() {
		var r Result
		err = rows.Scan(&r.RowID, &r.BookLabel, &r.UUID, &r.Content, &r.AddedOn, &r.EditedOn, &r.Fields, &r.Snippet)
		if err != nil {
			return nil, fmt.Errorf("scanning a row: %w", err)
		}

		if seen[r.RowID] {
			continue
		}
		seen[r.RowID] = true

		results = append(results, r)
	}

	return results, rows.Err()
}

// Find finds the notes matching the phrase, ordered and limited by opts
func Find(ctx context.DnoteCtx, phrase, bookName string, opts listflags.Options) ([]Result, error) {
	results, err := matchNotes(ctx, phrase, bookName, opts.Since, opts.Where)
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

	return results, nil
}

// matchNotes finds the notes matching the phrase. Notes matching whole words
// come first, followed by notes matching only part of a word.
func matchNotes(ctx context.DnoteCtx, phrase, bookName string, since int64, where []fields.Condition) ([]Result, error) {
	query := fts.EscapeQuery(phrase)

	seen := map[int]bool{}

	results, err := queryTable(ctx, "note_fts", query, bookName, since, where, seen)
	if err != nil {
		return nil, err
	}

	if !fts.CanMatchPartially(phrase) {
		return results, nil
	}

	partial, err := queryTable(ctx, "note_trigram", query, bookName, since, where, seen)
	if err != nil {
		return nil, err
	}

	return append(results, partial...), nil
}

// FindByFields lists the notes whose fields match opts.Where, in the book or
// in all books if bookName is empty, without a search phrase. Notes are
// ordered by opts.Sort, newest first for relevance, and the snippet is the
// start of the body.
func FindByFields(ctx context.DnoteCtx, bookName string, opts listflags.Options) ([]Result, error) {
	cond, args := fields.SQL(opts.Where, "note_field_values", "note_rowid", "notes.rowid")

	query := `SELECT
		notes.rowid,
		books.label,
		notes.uuid,
		notes.body,
		notes.added_on,
		notes.edited_on,
		notes.fields,
		substr(notes.body, 1, 200)
	FROM notes
	INNER JOIN books ON notes.book_uuid = books.uuid
	WHERE notes.deleted = false AND ` + cond

	if bookName != "" {
		if _, err := database.GetBookUUID(ctx.DB, bookName); err != nil {
			return nil, err
		}
		query += " AND books.label = ?"
		args = append(args, bookName)
	}
	if opts.Since != 0 {
		query += " AND (notes.added_on >= ? OR notes.edited_on >= ?)"
		args = append(args, opts.Since, opts.Since)
	}

	if opts.Sort == listflags.SortOldest {
		query += " ORDER BY notes.added_on ASC, notes.rowid ASC"
	} else {
		query += " ORDER BY notes.added_on DESC, notes.rowid DESC"
	}
	if opts.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, opts.Limit)
	}

	rows, err := ctx.DB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying notes by fields: %w", err)
	}
	defer rows.Close()

	results := []Result{}
	for rows.Next() {
		var r Result
		if err := rows.Scan(&r.RowID, &r.BookLabel, &r.UUID, &r.Content, &r.AddedOn, &r.EditedOn, &r.Fields, &r.Snippet); err != nil {
			return nil, fmt.Errorf("scanning a row: %w", err)
		}
		results = append(results, r)
	}

	return results, rows.Err()
}
