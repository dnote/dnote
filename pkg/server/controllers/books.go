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
	"fmt"
	"net/http"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"github.com/dnote/dnote/pkg/server/presenters"
	"github.com/gorilla/mux"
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
func listBooks(a *app.App, user database.User, ws database.Workspace, p listBooksParams) ([]presenters.Book, error) {
	books, err := a.GetBooks(ws, p.Name)
	if err != nil {
		return nil, fmt.Errorf("getting books: %w", err)
	}

	return presenters.PresentBooks(books), nil
}

// V3Index gets books
func (b *Books) V3Index(w http.ResponseWriter, r *http.Request) {
	var p listBooksParams
	if err := parseValues(r.URL.Query(), &p); err != nil {
		handleJSONError(w, fmt.Errorf("parsing query: %w", err), "getting books")
		return
	}

	respondAPI(w, r, b.app, http.StatusOK, p, listBooks)
}

// getBookParams is the path of GET /v3/books/{bookUUID}.
type getBookParams struct {
	UUID string `json:"uuid"`
}

// getBook runs GET /v3/books/{bookUUID}.
func getBook(a *app.App, user database.User, ws database.Workspace, p getBookParams) (presenters.Book, error) {
	if !helpers.ValidateUUID(p.UUID) {
		return presenters.Book{}, app.ErrInvalidUUID
	}

	book, err := a.GetBook(a.DB, ws, p.UUID)
	if err != nil {
		return presenters.Book{}, err
	}

	return presenters.PresentBook(book), nil
}

// V3Show gets a book
func (b *Books) V3Show(w http.ResponseWriter, r *http.Request) {
	p := getBookParams{UUID: mux.Vars(r)["bookUUID"]}
	respondAPI(w, r, b.app, http.StatusOK, p, getBook)
}

type createBookPayload struct {
	Name string `schema:"name" json:"name"`
}

// createBook runs POST /v3/books.
func createBook(a *app.App, user database.User, ws database.Workspace, p createBookPayload) (CreateBookResp, error) {
	book, err := a.CreateBook(ws, p.Name)
	if err != nil {
		return CreateBookResp{}, fmt.Errorf("inserting a book: %w", err)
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
		handleJSONError(w, fmt.Errorf("parsing request payload: %w", err), "creating a book")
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

// updateBook runs PATCH /v3/books/{bookUUID}.
func updateBook(a *app.App, user database.User, ws database.Workspace, p updateBookPayload) (UpdateBookResp, error) {
	if !helpers.ValidateUUID(p.UUID) {
		return UpdateBookResp{}, app.ErrInvalidUUID
	}

	var book database.Book
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		book, err = a.GetBook(tx, ws, p.UUID)
		if err != nil {
			return err
		}

		book, err = a.UpdateBook(tx, ws, book, p.Name)
		if err != nil {
			return fmt.Errorf("updating a book: %w", err)
		}

		return nil
	})
	if err != nil {
		return UpdateBookResp{}, err
	}

	return UpdateBookResp{Book: presenters.PresentBook(book)}, nil
}

// V3Update updates a book
func (b *Books) V3Update(w http.ResponseWriter, r *http.Request) {
	var p updateBookPayload
	if err := parseRequestData(r, &p); err != nil {
		handleJSONError(w, fmt.Errorf("decoding payload: %w", err), "updating a book")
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
func deleteBook(a *app.App, user database.User, ws database.Workspace, p deleteBookParams) (deleteBookResp, error) {
	if !helpers.ValidateUUID(p.UUID) {
		return deleteBookResp{}, app.ErrInvalidUUID
	}

	var book database.Book
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		book, err = a.GetBook(tx, ws, p.UUID)
		if err != nil {
			return err
		}

		book, err = a.DeleteBook(tx, ws, book)
		if err != nil {
			return fmt.Errorf("deleting the book: %w", err)
		}

		return nil
	})
	if err != nil {
		return deleteBookResp{}, err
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
