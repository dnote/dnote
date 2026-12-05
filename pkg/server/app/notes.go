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

package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/fields"
	"github.com/dnote/dnote/pkg/search"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"github.com/dnote/dnote/pkg/server/permissions"
	"gorm.io/gorm"
)

// CreateNote creates a note in the user's book with the next usn and updates the user's max_usn.
// noteFields may be nil for no fields.
// It returns the created note with its book and user loaded.
func (a *App) CreateNote(user database.User, bookUUID, content string, addedOn *int64, editedOn *int64, client string, noteFields fields.Fields) (database.Note, error) {
	if err := noteFields.Validate(); err != nil {
		return database.Note{}, FieldsError{err}
	}

	book, err := getUserBook(a.DB, user.ID, bookUUID)
	if err != nil {
		return database.Note{}, err
	}

	var noteAddedOn int64
	if addedOn == nil {
		noteAddedOn = a.Clock.Now().UnixNano()
	} else {
		noteAddedOn = *addedOn
	}

	var noteEditedOn int64
	if editedOn == nil {
		noteEditedOn = 0
	} else {
		noteEditedOn = *editedOn
	}

	uuid, err := helpers.GenUUID()
	if err != nil {
		return database.Note{}, err
	}

	note := database.Note{
		UUID:     uuid,
		BookUUID: bookUUID,
		UserID:   user.ID,
		AddedOn:  noteAddedOn,
		EditedOn: noteEditedOn,
		Body:     content,
		Fields:   noteFields.String(),
		Client:   client,
	}

	err = a.DB.Transaction(func(tx *gorm.DB) error {
		nextUSN, err := incrementUserUSN(tx, user.ID)
		if err != nil {
			return fmt.Errorf("incrementing user max_usn: %w", err)
		}

		note.USN = nextUSN
		if err := tx.Create(&note).Error; err != nil {
			return fmt.Errorf("inserting note: %w", err)
		}

		return nil
	})
	if err != nil {
		return database.Note{}, err
	}

	// preload associations
	note.User = user
	note.Book = book

	return note, nil
}

// UpdateNoteParams is the parameters for updating a note
type UpdateNoteParams struct {
	BookUUID *string
	Content  *string
	// Fields changes the note's fields. nil or an empty patch leaves them as they are.
	Fields *fields.Patch
}

// GetBookUUID gets the bookUUID from the UpdateNoteParams
func (r UpdateNoteParams) GetBookUUID() string {
	if r.BookUUID == nil {
		return ""
	}

	return *r.BookUUID
}

// GetContent gets the content from the UpdateNoteParams
func (r UpdateNoteParams) GetContent() string {
	if r.Content == nil {
		return ""
	}

	return *r.Content
}

// UpdateNote updates a note with the next usn and updates the user's max_usn.
// It returns the note with its book and user loaded.
func (a *App) UpdateNote(tx *gorm.DB, user database.User, note database.Note, p *UpdateNoteParams) (database.Note, error) {
	if p.Fields != nil && !p.Fields.IsEmpty() {
		if err := p.Fields.Validate(); err != nil {
			return note, FieldsError{err}
		}

		cur, err := fields.Parse(note.Fields)
		if err != nil {
			return note, fmt.Errorf("decoding the fields of note %s: %w", note.UUID, err)
		}

		next := fields.Apply(cur, *p.Fields)
		if err := next.Validate(); err != nil {
			return note, FieldsError{err}
		}

		note.Fields = next.String()
	}

	nextUSN, err := incrementUserUSN(tx, user.ID)
	if err != nil {
		return note, fmt.Errorf("incrementing user max_usn: %w", err)
	}

	if p.BookUUID != nil {
		note.BookUUID = p.GetBookUUID()
	}
	if p.Content != nil {
		note.Body = p.GetContent()
	}

	note.USN = nextUSN
	note.EditedOn = a.Clock.Now().UnixNano()
	note.Deleted = false

	if err := tx.Save(&note).Error; err != nil {
		return note, fmt.Errorf("editing note: %w", err)
	}

	book, err := getUserBook(tx, user.ID, note.BookUUID)
	if err != nil {
		return note, fmt.Errorf("finding book %s to preload: %w", note.BookUUID, err)
	}

	// preload associations
	note.User = user
	note.Book = book

	return note, nil
}

// DeleteNote marks a note deleted with the next usn and updates the user's max_usn
func (a *App) DeleteNote(tx *gorm.DB, user database.User, note database.Note) (database.Note, error) {
	nextUSN, err := incrementUserUSN(tx, user.ID)
	if err != nil {
		return note, fmt.Errorf("incrementing user max_usn: %w", err)
	}

	if err := tx.Model(&note).
		Updates(map[string]any{
			"usn":     nextUSN,
			"deleted": true,
			"body":    "",
			"fields":  "{}",
		}).Error; err != nil {
		return note, fmt.Errorf("deleting note: %w", err)
	}

	return note, nil
}

// GetNote finds a note that the user can view. user may be a guest.
func (a *App) GetNote(uuid string, user *database.User) (database.Note, bool, error) {
	if !helpers.ValidateUUID(uuid) {
		return database.Note{}, false, nil
	}

	var note database.Note
	err := database.PreloadNote(a.DB.Where("notes.uuid = ? AND deleted = ?", uuid, false)).Find(&note).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return database.Note{}, false, nil
	} else if err != nil {
		return database.Note{}, false, fmt.Errorf("finding note: %w", err)
	}

	if ok := permissions.ViewNote(user, note); !ok {
		return database.Note{}, false, nil
	}

	return note, true, nil
}

// GetUserNote finds the user's note by uuid, with its book loaded.
func (a *App) GetUserNote(tx *gorm.DB, user database.User, uuid string) (database.Note, error) {
	var note database.Note
	err := tx.Where("uuid = ? AND user_id = ?", uuid, user.ID).Preload("Book").First(&note).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return note, ErrNotFound
	} else if err != nil {
		return note, fmt.Errorf("finding note: %w", err)
	}

	return note, nil
}

// GetUserNoteByUUID retrives a digest by the uuid for the given user
func (a *App) GetUserNoteByUUID(userID int, uuid string) (*database.Note, error) {
	var ret database.Note
	err := a.DB.Where("user_id = ? AND uuid = ?", userID, uuid).First(&ret).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("finding digest: %w", err)
	}

	return &ret, nil
}

// GetNotesParams is params for finding notes
type GetNotesParams struct {
	Year    int
	Month   int
	Page    int
	Books   []string
	Search  string // words that a note must all contain
	PerPage int
	// Where are conditions on fields, like status=ready, that every note
	// must match. See fields.ParseCondition.
	Where []string
}

// wordMatches selects the notes matching whole words, with partial = 0.
const wordMatches = `
SELECT rowid, snippet(notes_fts, 0, '<dnotehl>', '</dnotehl>', '...', 50) AS body, 0 AS partial
FROM notes_fts WHERE notes_fts MATCH @query`

// partialMatches selects the notes matching only part of a word, with partial = 1.
const partialMatches = `
SELECT rowid, snippet(notes_trigram, 0, '<dnotehl>', '</dnotehl>', '...', 64) AS body, 1 AS partial
FROM notes_trigram WHERE notes_trigram MATCH @query
AND rowid NOT IN (SELECT rowid FROM notes_fts WHERE notes_fts MATCH @query)`

// searchMatches returns a query selecting the rowid and snippet of the notes
// matching the search.
func searchMatches(q string) (string, map[string]any) {
	args := map[string]any{"query": search.EscapeQuery(q)}

	if search.CanMatchPartially(q) {
		return wordMatches + "\nUNION ALL" + partialMatches, args
	}
	return wordMatches, args
}

// parseWhere parses conditions on fields.
func parseWhere(where []string) ([]fields.Condition, error) {
	conds, err := fields.ParseConditions(where)
	if err != nil {
		return nil, FieldsError{err}
	}

	return conds, nil
}

// whereFields adds conditions on fields to conn.
func whereFields(conn *gorm.DB, conds []fields.Condition) *gorm.DB {
	if len(conds) == 0 {
		return conn
	}

	cond, args := fields.SQL(conds, "note_field_values", "note_id", "notes.id")
	return conn.Where(cond, args...)
}

func getNotesBaseQuery(db *gorm.DB, userID int, q GetNotesParams, where []fields.Condition) *gorm.DB {
	conn := db.Where(
		"notes.user_id = ? AND notes.deleted = ?",
		userID, false,
	)
	conn = whereFields(conn, where)

	if strings.TrimSpace(q.Search) != "" {
		conn = conn.Select(`
notes.id,
notes.uuid,
notes.created_at,
notes.updated_at,
notes.book_uuid,
notes.user_id,
notes.added_on,
notes.edited_on,
notes.usn,
notes.deleted,
notes.fields,
matches.body`)
		matches, args := searchMatches(q.Search)
		conn = conn.Joins("INNER JOIN ("+matches+") AS matches ON matches.rowid = notes.id", args)
	}

	if len(q.Books) > 0 {
		conn = conn.Joins("INNER JOIN books ON books.uuid = notes.book_uuid").
			Where("books.label in (?)", q.Books)
	}

	if q.Year != 0 || q.Month != 0 {
		dateLowerbound, dateUpperbound := getDateBounds(q.Year, q.Month)
		conn = conn.Where("notes.added_on >= ? AND notes.added_on < ?", dateLowerbound, dateUpperbound)
	}

	return conn
}

func getDateBounds(year, month int) (int64, int64) {
	var yearUpperbound, monthUpperbound int

	if month == 12 {
		monthUpperbound = 1
		yearUpperbound = year + 1
	} else {
		monthUpperbound = month + 1
		yearUpperbound = year
	}

	lower := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC).UnixNano()
	upper := time.Date(yearUpperbound, time.Month(monthUpperbound), 1, 0, 0, 0, 0, time.UTC).UnixNano()

	return lower, upper
}

func orderGetNotes(conn *gorm.DB, q GetNotesParams) *gorm.DB {
	if strings.TrimSpace(q.Search) != "" {
		conn = conn.Order("matches.partial")
	}

	return conn.Order("notes.updated_at DESC, notes.id DESC")
}

func paginate(conn *gorm.DB, page, perPage int) *gorm.DB {
	// Paginate
	if page > 0 {
		offset := perPage * (page - 1)
		conn = conn.Offset(offset)
	}

	conn = conn.Limit(perPage)

	return conn
}

// GetNotesResult is the result of getting notes
type GetNotesResult struct {
	Notes []database.Note
	Total int64
}

// GetNotes returns a list of matching notes
func (a *App) GetNotes(userID int, params GetNotesParams) (GetNotesResult, error) {
	where, err := parseWhere(params.Where)
	if err != nil {
		return GetNotesResult{}, err
	}

	conn := getNotesBaseQuery(a.DB, userID, params, where)

	var total int64
	if err := conn.Model(database.Note{}).Count(&total).Error; err != nil {
		return GetNotesResult{}, fmt.Errorf("counting total: %w", err)
	}

	notes := []database.Note{}
	if total != 0 {
		conn = orderGetNotes(conn, params)
		conn = database.PreloadNote(conn)
		conn = paginate(conn, params.Page, params.PerPage)

		if err := conn.Find(&notes).Error; err != nil {
			return GetNotesResult{}, fmt.Errorf("finding notes: %w", err)
		}
	}

	res := GetNotesResult{
		Notes: notes,
		Total: total,
	}

	return res, nil
}
