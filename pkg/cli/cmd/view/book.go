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
	"database/sql"
	"fmt"
	"io"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/fields"
)

// bookInfo is an information about the book to be printed on screen
type bookInfo struct {
	UUID      string
	BookLabel string
	NoteCount int
}

// getNewlineIdx returns the rune index of newline character in a string
func getNewlineIdx(str string) int {
	runes := []rune(str)
	for i, r := range runes {
		if r == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
			return i
		}
		if r == '\n' {
			return i
		}
	}

	return -1
}

// formatBody returns an excerpt of the given raw note content and a boolean
// indicating if the returned string has been excertped
func formatBody(noteBody string) (string, bool) {
	trimmed := strings.TrimRight(noteBody, "\r\n")
	runes := []rune(trimmed)
	newlineIdx := getNewlineIdx(trimmed)

	if newlineIdx > -1 {
		ret := strings.Trim(string(runes[0:newlineIdx]), " ")

		return ret, true
	}

	return strings.Trim(string(runes), " "), false
}

func printBookLine(w io.Writer, info bookInfo, nameOnly bool) {
	if nameOnly {
		fmt.Fprintln(w, info.BookLabel)
	} else {
		fmt.Fprintf(w, "%s %s\n", info.BookLabel, log.ColorYellow.Sprintf("(%d)", info.NoteCount))
	}
}

func queryBooks(ctx context.DnoteCtx) ([]bookInfo, error) {
	db := ctx.DB

	rows, err := db.Query(`SELECT books.uuid, books.label, count(notes.uuid) note_count
	FROM books
	LEFT JOIN notes ON notes.book_uuid = books.uuid AND notes.deleted = false
	WHERE books.deleted = false
	GROUP BY books.uuid
	ORDER BY books.label ASC;`)
	if err != nil {
		return nil, fmt.Errorf("querying books: %w", err)
	}
	defer rows.Close()

	infos := []bookInfo{}
	for rows.Next() {
		var info bookInfo
		err = rows.Scan(&info.UUID, &info.BookLabel, &info.NoteCount)
		if err != nil {
			return nil, fmt.Errorf("scanning a row: %w", err)
		}

		infos = append(infos, info)
	}

	return infos, rows.Err()
}

func listBooks(ctx context.DnoteCtx, w io.Writer, nameOnly bool) error {
	infos, err := queryBooks(ctx)
	if err != nil {
		return err
	}

	for _, info := range infos {
		printBookLine(w, info, nameOnly)
	}

	return nil
}

// listBooksJSON prints books as a JSON array of objects, or of labels if
// nameOnly is set
func listBooksJSON(ctx context.DnoteCtx, w io.Writer, nameOnly bool) error {
	infos, err := queryBooks(ctx)
	if err != nil {
		return err
	}

	if nameOnly {
		labels := []string{}
		for _, info := range infos {
			labels = append(labels, info.BookLabel)
		}

		return output.JSON(w, labels)
	}

	books := []output.BookJSON{}
	for _, info := range infos {
		books = append(books, output.BookJSON{
			UUID:      info.UUID,
			Label:     info.BookLabel,
			NoteCount: info.NoteCount,
		})
	}

	return output.JSON(w, books)
}

func queryNotes(ctx context.DnoteCtx, bookName string, opts listflags.Options) ([]database.NoteInfo, error) {
	db := ctx.DB

	var bookUUID string
	err := db.QueryRow("SELECT uuid FROM books WHERE label = ?", bookName).Scan(&bookUUID)
	if err == sql.ErrNoRows {
		return nil, database.NotFoundf("book not found")
	} else if err != nil {
		return nil, fmt.Errorf("querying the book: %w", err)
	}

	query := "SELECT rowid, uuid, body, added_on, edited_on, fields FROM notes WHERE book_uuid = ? AND deleted = ?"
	args := []any{bookUUID, false}

	if opts.Since != 0 {
		query += " AND (added_on >= ? OR edited_on >= ?)"
		args = append(args, opts.Since, opts.Since)
	}

	if len(opts.Where) > 0 {
		where, whereArgs := fields.SQL(opts.Where, "note_field_values", "note_rowid", "notes.rowid")
		query += " AND " + where
		args = append(args, whereArgs...)
	}

	if opts.Sort == listflags.SortNewest {
		query += " ORDER BY added_on DESC, rowid DESC"
	} else {
		query += " ORDER BY added_on ASC, rowid ASC"
	}

	if opts.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, opts.Limit)
	}

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying notes: %w", err)
	}
	defer rows.Close()

	infos := []database.NoteInfo{}
	for rows.Next() {
		info := database.NoteInfo{BookLabel: bookName}
		err = rows.Scan(&info.RowID, &info.UUID, &info.Content, &info.AddedOn, &info.EditedOn, &info.Fields)
		if err != nil {
			return nil, fmt.Errorf("scanning a row: %w", err)
		}

		infos = append(infos, info)
	}

	return infos, rows.Err()
}

func listNotes(ctx context.DnoteCtx, w io.Writer, bookName string, opts listflags.Options) error {
	infos, err := queryNotes(ctx, bookName, opts)
	if err != nil {
		return err
	}

	fmt.Fprintf(w, "on book %s\n", bookName)

	for _, info := range infos {
		body, isExcerpt := formatBody(info.Content)

		rowid := log.ColorYellow.Sprintf("(%d)", info.RowID)
		if isExcerpt {
			body = fmt.Sprintf("%s %s", body, log.ColorYellow.Sprintf("[---More---]"))
		}

		fmt.Fprintf(w, "%s %s\n", rowid, body)
	}

	return nil
}

func listNotesJSON(ctx context.DnoteCtx, w io.Writer, bookName string, opts listflags.Options) error {
	infos, err := queryNotes(ctx, bookName, opts)
	if err != nil {
		return err
	}

	notes := []output.NoteJSON{}
	for _, info := range infos {
		notes = append(notes, output.NewNoteJSON(info))
	}

	return output.JSON(w, notes)
}
