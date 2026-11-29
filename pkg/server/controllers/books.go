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
	"github.com/dnote/dnote/pkg/server/context"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"github.com/dnote/dnote/pkg/server/presenters"
	"github.com/gorilla/mux"
	pkgErrors "github.com/pkg/errors"
	"gorm.io/gorm"
)

// NewBooks creates a new Books controller.
// It panics if the necessary templates are not parsed.
func NewBooks(app *app.App) *Books {
	return &Books{
		app: app,
	}
}

// Books is a user controller.
type Books struct {
	app *app.App
}

// listBooksParams is the query of GET /v3/books.
type listBooksParams struct {
	Name string `schema:"name" json:"name"`
}

// listBooks runs GET /v3/books.
func listBooks(a *app.App, user database.User, p listBooksParams) ([]presenters.Book, error) {
	conn := a.DB.Where("user_id = ? AND NOT deleted", user.ID).Order("label ASC")
	if p.Name != "" {
		part := fmt.Sprintf("%%%s%%", p.Name)
		conn = conn.Where("LOWER(label) LIKE ?", part)
	}

	var books []database.Book
	if err := conn.Find(&books).Error; err != nil {
		return nil, pkgErrors.Wrap(err, "finding books")
	}

	return presenters.PresentBooks(books), nil
}

// V3Index gets books
func (b *Books) V3Index(w http.ResponseWriter, r *http.Request) {
	var p listBooksParams
	if err := parseValues(r.URL.Query(), &p); err != nil {
		handleJSONError(w, pkgErrors.Wrap(err, "parsing query"), "getting books")
		return
	}

	respondAPI(w, r, b.app, http.StatusOK, p, listBooks)
}

// V3Show gets a book
func (b *Books) V3Show(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		handleJSONError(w, app.ErrLoginRequired, "login required")
		return
	}

	vars := mux.Vars(r)
	bookUUID := vars["bookUUID"]

	if !helpers.ValidateUUID(bookUUID) {
		handleJSONError(w, app.ErrInvalidUUID, "login required")
		return
	}

	var book database.Book
	err := b.app.DB.Where("uuid = ? AND user_id = ?", bookUUID, user.ID).First(&book).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		handleJSONError(w, err, "finding the book")
		return
	}

	respondJSON(w, http.StatusOK, presenters.PresentBook(book))
}

type createBookPayload struct {
	Name string `schema:"name" json:"name"`
}

// createBook runs POST /v3/books.
func createBook(a *app.App, user database.User, p createBookPayload) (CreateBookResp, error) {
	book, err := a.CreateBook(user, p.Name)
	if err != nil {
		return CreateBookResp{}, pkgErrors.Wrap(err, "inserting a book")
	}

	return CreateBookResp{Book: presenters.PresentBook(book)}, nil
}

// CreateBookResp is the response from create book api
type CreateBookResp struct {
	Book presenters.Book `json:"book"`
}

// V3Create creates a book
func (b *Books) V3Create(w http.ResponseWriter, r *http.Request) {
	var p createBookPayload
	if err := parseRequestData(r, &p); err != nil {
		handleJSONError(w, pkgErrors.Wrap(err, "parsing request payload"), "creating a book")
		return
	}

	respondAPI(w, r, b.app, http.StatusCreated, p, createBook)
}

type updateBookPayload struct {
	// UUID is the book to update, from the path.
	UUID string  `schema:"-" json:"uuid"`
	Name *string `schema:"name" json:"name"`
}

// UpdateBookResp is the response from update book api
type UpdateBookResp struct {
	Book presenters.Book `json:"book"`
}

// getBook finds a book of the user.
func getBook(db *gorm.DB, user database.User, uuid string) (database.Book, error) {
	var book database.Book
	err := db.Where("user_id = ? AND uuid = ?", user.ID, uuid).First(&book).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return book, app.ErrNotFound
	} else if err != nil {
		return book, pkgErrors.Wrap(err, "finding book")
	}

	return book, nil
}

// updateBook runs PATCH /v3/books/{bookUUID}.
func updateBook(a *app.App, user database.User, p updateBookPayload) (UpdateBookResp, error) {
	if !helpers.ValidateUUID(p.UUID) {
		return UpdateBookResp{}, app.ErrInvalidUUID
	}

	tx := a.DB.Begin()

	book, err := getBook(tx, user, p.UUID)
	if err != nil {
		tx.Rollback()
		return UpdateBookResp{}, err
	}

	book, err = a.UpdateBook(tx, user, book, p.Name)
	if err != nil {
		tx.Rollback()
		return UpdateBookResp{}, pkgErrors.Wrap(err, "updating a book")
	}

	if err := tx.Commit().Error; err != nil {
		return UpdateBookResp{}, pkgErrors.Wrap(err, "committing")
	}

	return UpdateBookResp{Book: presenters.PresentBook(book)}, nil
}

// V3Update updates a book
func (b *Books) V3Update(w http.ResponseWriter, r *http.Request) {
	var p updateBookPayload
	if err := parseRequestData(r, &p); err != nil {
		handleJSONError(w, pkgErrors.Wrap(err, "decoding payload"), "updating a book")
		return
	}
	p.UUID = mux.Vars(r)["bookUUID"]

	respondAPI(w, r, b.app, http.StatusOK, p, updateBook)
}

// deleteBookParams is the path of DELETE /v3/books/{bookUUID}.
type deleteBookParams struct {
	UUID string `json:"uuid"`
}

// deleteBookResp is the response from delete book api
type deleteBookResp struct {
	Status int             `json:"status"`
	Book   presenters.Book `json:"book"`
}

// deleteBook runs DELETE /v3/books/{bookUUID}. It deletes the notes in the book too.
func deleteBook(a *app.App, user database.User, p deleteBookParams) (deleteBookResp, error) {
	if !helpers.ValidateUUID(p.UUID) {
		return deleteBookResp{}, app.ErrInvalidUUID
	}

	tx := a.DB.Begin()

	book, err := getBook(tx, user, p.UUID)
	if err != nil {
		tx.Rollback()
		return deleteBookResp{}, err
	}

	var notes []database.Note
	if err := tx.Where("book_uuid = ? AND NOT deleted", book.UUID).Order("usn ASC").Find(&notes).Error; err != nil {
		tx.Rollback()
		return deleteBookResp{}, pkgErrors.Wrap(err, "finding notes for the book")
	}

	for _, note := range notes {
		if _, err := a.DeleteNote(tx, user, note); err != nil {
			tx.Rollback()
			return deleteBookResp{}, pkgErrors.Wrap(err, "deleting a note in the book")
		}
	}

	book, err = a.DeleteBook(tx, user, book)
	if err != nil {
		tx.Rollback()
		return deleteBookResp{}, pkgErrors.Wrap(err, "deleting the book")
	}

	if err := tx.Commit().Error; err != nil {
		return deleteBookResp{}, pkgErrors.Wrap(err, "committing")
	}

	return deleteBookResp{Status: http.StatusOK, Book: presenters.PresentBook(book)}, nil
}

// V3Delete deletes a book
func (b *Books) V3Delete(w http.ResponseWriter, r *http.Request) {
	p := deleteBookParams{UUID: mux.Vars(r)["bookUUID"]}
	respondAPI(w, r, b.app, http.StatusOK, p, deleteBook)
}

// IndexOptions is a handler for OPTIONS endpoint for notes
func (b *Books) IndexOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Version")
}
