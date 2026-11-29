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

package controllers

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"github.com/dnote/dnote/pkg/server/operations"
	"github.com/dnote/dnote/pkg/server/presenters"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
)

// NewNotes creates a new Notes controller.
// It panics if the necessary templates are not parsed.
func NewNotes(app *app.App) *Notes {
	return &Notes{
		app: app,
	}
}

var notesPerPage = 30

// Notes is a user controller.
type Notes struct {
	app *app.App
}

// listNotesParams is the query of GET /v3/notes.
type listNotesParams struct {
	Q     string   `schema:"q" json:"q"`
	Book  []string `schema:"book" json:"book"`
	Page  int      `schema:"page" json:"page"`
	Year  int      `schema:"year" json:"year"`
	Month int      `schema:"month" json:"month"`
}

// GetNotesResponse is a reponse by getNotesHandler
type GetNotesResponse struct {
	Notes []presenters.Note `json:"notes"`
	Total int64             `json:"total"`
}

// listNotes runs GET /v3/notes.
func listNotes(a *app.App, user database.User, p listNotesParams) (GetNotesResponse, error) {
	if p.Page == 0 {
		p.Page = 1
	}
	if p.Page < 1 {
		return GetNotesResponse{}, fmt.Errorf("invalid page %d", p.Page)
	}
	if p.Month != 0 && (p.Month < 1 || p.Month > 12) {
		return GetNotesResponse{}, fmt.Errorf("invalid month %d", p.Month)
	}

	res, err := a.GetNotes(user.ID, app.GetNotesParams{
		Year:    p.Year,
		Month:   p.Month,
		Page:    p.Page,
		Search:  p.Q,
		Books:   p.Book,
		PerPage: notesPerPage,
	})
	if err != nil {
		return GetNotesResponse{}, fmt.Errorf("getting notes: %w", err)
	}

	return GetNotesResponse{Notes: presenters.PresentNotes(res.Notes), Total: res.Total}, nil
}

// V3Index is a v3 handler for getting notes
func (n *Notes) V3Index(w http.ResponseWriter, r *http.Request) {
	var p listNotesParams
	if err := parseValues(r.URL.Query(), &p); err != nil {
		handleJSONError(w, fmt.Errorf("parsing query: %w", err), "getting notes")
		return
	}

	respondAPI(w, r, n.app, http.StatusOK, p, listNotes)
}

// getNoteParams is the path of GET /v3/notes/{noteUUID}.
type getNoteParams struct {
	UUID string `json:"uuid"`
}

// getNote runs GET /v3/notes/{noteUUID}.
func getNote(a *app.App, user database.User, p getNoteParams) (presenters.Note, error) {
	note, ok, err := operations.GetNote(a.DB, p.UUID, &user)
	if err != nil {
		return presenters.Note{}, fmt.Errorf("finding note: %w", err)
	}
	if !ok {
		return presenters.Note{}, app.ErrNotFound
	}

	return presenters.PresentNote(note), nil
}

// V3Show is api for show
func (n *Notes) V3Show(w http.ResponseWriter, r *http.Request) {
	p := getNoteParams{UUID: mux.Vars(r)["noteUUID"]}
	respondAPI(w, r, n.app, http.StatusOK, p, getNote)
}

type createNotePayload struct {
	BookUUID string `schema:"book_uuid" json:"book_uuid"`
	Content  string `schema:"content" json:"content"`
	AddedOn  *int64 `schema:"added_on" json:"added_on"`
	EditedOn *int64 `schema:"edited_on" json:"edited_on"`
	// Client is the app that adds the note.
	Client string `schema:"-" json:"-"`
}

func validateCreateNotePayload(p createNotePayload) error {
	if p.BookUUID == "" {
		return app.ErrBookUUIDRequired
	}

	return nil
}

// createNote runs POST /v3/notes.
func createNote(a *app.App, user database.User, p createNotePayload) (CreateNoteResp, error) {
	if err := validateCreateNotePayload(p); err != nil {
		return CreateNoteResp{}, err
	}

	var book database.Book
	err := a.DB.Where("uuid = ? AND user_id = ?", p.BookUUID, user.ID).First(&book).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CreateNoteResp{}, app.ErrNotFound
	} else if err != nil {
		return CreateNoteResp{}, fmt.Errorf("finding book %s: %w", p.BookUUID, err)
	}

	note, err := a.CreateNote(user, p.BookUUID, p.Content, p.AddedOn, p.EditedOn, p.Client)
	if err != nil {
		return CreateNoteResp{}, fmt.Errorf("creating note: %w", err)
	}

	// preload associations
	note.User = user
	note.Book = book

	return CreateNoteResp{Result: presenters.PresentNote(note)}, nil
}

// CreateNoteResp is a response for creating a note
type CreateNoteResp struct {
	Result presenters.Note `json:"result"`
}

// V3Create creates note
func (n *Notes) V3Create(w http.ResponseWriter, r *http.Request) {
	var p createNotePayload
	if err := parseRequestData(r, &p); err != nil {
		handleJSONError(w, fmt.Errorf("parsing request payload: %w", err), "creating note")
		return
	}
	p.Client = getClientType(r)

	respondAPI(w, r, n.app, http.StatusCreated, p, createNote)
}

// deleteNoteParams is the path of DELETE /v3/notes/{noteUUID}.
type deleteNoteParams struct {
	UUID string `json:"uuid"`
}

type DeleteNoteResp struct {
	Status int             `json:"status"`
	Result presenters.Note `json:"result"`
}

// deleteNote runs DELETE /v3/notes/{noteUUID}.
func deleteNote(a *app.App, user database.User, p deleteNoteParams) (DeleteNoteResp, error) {
	if !helpers.ValidateUUID(p.UUID) {
		return DeleteNoteResp{}, app.ErrInvalidUUID
	}

	tx := a.DB.Begin()

	var note database.Note
	err := tx.Where("uuid = ? AND user_id = ?", p.UUID, user.ID).Preload("Book").First(&note).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		tx.Rollback()
		return DeleteNoteResp{}, app.ErrNotFound
	} else if err != nil {
		tx.Rollback()
		return DeleteNoteResp{}, fmt.Errorf("finding note: %w", err)
	}

	note, err = a.DeleteNote(tx, user, note)
	if err != nil {
		tx.Rollback()
		return DeleteNoteResp{}, fmt.Errorf("deleting note: %w", err)
	}

	if err := tx.Commit().Error; err != nil {
		return DeleteNoteResp{}, fmt.Errorf("committing: %w", err)
	}

	return DeleteNoteResp{Status: http.StatusNoContent, Result: presenters.PresentNote(note)}, nil
}

// V3Delete deletes note
func (n *Notes) V3Delete(w http.ResponseWriter, r *http.Request) {
	p := deleteNoteParams{UUID: mux.Vars(r)["noteUUID"]}
	respondAPI(w, r, n.app, http.StatusOK, p, deleteNote)
}

type updateNotePayload struct {
	// UUID is the note to update, from the path.
	UUID     string  `schema:"-" json:"uuid"`
	BookUUID *string `schema:"book_uuid" json:"book_uuid"`
	Content  *string `schema:"content" json:"content"`
}

func validateUpdateNotePayload(p updateNotePayload) error {
	if p.BookUUID == nil && p.Content == nil {
		return app.ErrEmptyUpdate
	}

	return nil
}

// updateNote runs PATCH /v3/notes/{noteUUID}.
func updateNote(a *app.App, user database.User, p updateNotePayload) (updateNoteResp, error) {
	if err := validateUpdateNotePayload(p); err != nil {
		return updateNoteResp{}, err
	}

	var note database.Note
	err := a.DB.Where("uuid = ? AND user_id = ?", p.UUID, user.ID).First(&note).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return updateNoteResp{}, app.ErrNotFound
	} else if err != nil {
		return updateNoteResp{}, fmt.Errorf("finding note: %w", err)
	}

	tx := a.DB.Begin()

	note, err = a.UpdateNote(tx, user, note, &app.UpdateNoteParams{
		BookUUID: p.BookUUID,
		Content:  p.Content,
	})
	if err != nil {
		tx.Rollback()
		return updateNoteResp{}, fmt.Errorf("updating note: %w", err)
	}

	var book database.Book
	if err := tx.Where("uuid = ? AND user_id = ?", note.BookUUID, user.ID).First(&book).Error; err != nil {
		tx.Rollback()
		return updateNoteResp{}, fmt.Errorf("finding book %s to preload: %w", note.BookUUID, err)
	}

	tx.Commit()

	// preload associations
	note.User = user
	note.Book = book

	return updateNoteResp{Status: http.StatusOK, Result: presenters.PresentNote(note)}, nil
}

type updateNoteResp struct {
	Status int             `json:"status"`
	Result presenters.Note `json:"result"`
}

// V3Update updates a note
func (n *Notes) V3Update(w http.ResponseWriter, r *http.Request) {
	var p updateNotePayload
	if err := parseRequestData(r, &p); err != nil {
		handleJSONError(w, fmt.Errorf("decoding params: %w", err), "updating note")
		return
	}
	p.UUID = mux.Vars(r)["noteUUID"]

	respondAPI(w, r, n.app, http.StatusOK, p, updateNote)
}

// IndexOptions is a handler for OPTIONS endpoint for notes
func (n *Notes) IndexOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Methods", "POST")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Version")
}
