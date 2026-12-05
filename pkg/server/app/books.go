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

	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"gorm.io/gorm"
)

// CreateBook creates a book in the workspace with the next usn and updates the workspace's max_usn
func (a *App) CreateBook(ws database.Workspace, name string) (database.Book, error) {
	if err := validateBookName(name); err != nil {
		return database.Book{}, err
	}
	if _, ok, err := a.GetBookByLabel(ws, name); err != nil {
		return database.Book{}, fmt.Errorf("checking duplicate: %w", err)
	} else if ok {
		return database.Book{}, ErrDuplicateBook
	}

	uuid, err := helpers.GenUUID()
	if err != nil {
		return database.Book{}, err
	}

	book := database.Book{
		UUID:        uuid,
		UserID:      ws.UserID,
		WorkspaceID: ws.ID,
		Label:       name,
		AddedOn:     a.Clock.Now().UnixNano(),
	}

	err = a.DB.Transaction(func(tx *gorm.DB) error {
		nextUSN, err := incrementWorkspaceUSN(tx, ws.ID)
		if err != nil {
			return fmt.Errorf("incrementing workspace max_usn: %w", err)
		}

		book.USN = nextUSN
		if err := tx.Create(&book).Error; err != nil {
			return fmt.Errorf("inserting book: %w", err)
		}

		return nil
	})
	if err != nil {
		return database.Book{}, err
	}

	return book, nil
}

// GetBookByLabel finds the book with the given label in the workspace.
func (a *App) GetBookByLabel(ws database.Workspace, label string) (database.Book, bool, error) {
	var book database.Book
	err := a.DB.Where("workspace_id = ? AND label = ? AND NOT deleted", ws.ID, label).First(&book).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return book, false, nil
	} else if err != nil {
		return book, false, fmt.Errorf("finding book: %w", err)
	}

	return book, true, nil
}

// likeEscaper escapes the LIKE wildcards in a pattern.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// GetBooks returns the books in the workspace ordered by label. If name is
// not empty, it returns only the books whose label contains it.
func (a *App) GetBooks(ws database.Workspace, name string) ([]database.Book, error) {
	conn := a.DB.Where("workspace_id = ? AND NOT deleted", ws.ID).Order("label ASC")
	if name != "" {
		part := "%" + likeEscaper.Replace(name) + "%"
		conn = conn.Where(`label LIKE ? ESCAPE '\'`, part)
	}

	var books []database.Book
	if err := conn.Find(&books).Error; err != nil {
		return nil, fmt.Errorf("finding books: %w", err)
	}

	return books, nil
}

// getBook finds the book in the workspace by uuid.
func getBook(db *gorm.DB, ws database.Workspace, uuid string) (database.Book, error) {
	var book database.Book
	err := db.Where("uuid = ? AND workspace_id = ?", uuid, ws.ID).First(&book).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return book, ErrNotFound
	} else if err != nil {
		return book, fmt.Errorf("finding book %s: %w", uuid, err)
	}

	return book, nil
}

// GetBook finds the book in the workspace by uuid.
func (a *App) GetBook(tx *gorm.DB, ws database.Workspace, uuid string) (database.Book, error) {
	return getBook(tx, ws, uuid)
}

// DeleteBook marks a book and its notes deleted with the next usns and updates the workspace's max_usn
func (a *App) DeleteBook(tx *gorm.DB, ws database.Workspace, book database.Book) (database.Book, error) {
	if ws.ID != book.WorkspaceID {
		return book, errors.New("Not allowed")
	}

	var notes []database.Note
	if err := tx.Where("book_uuid = ? AND NOT deleted", book.UUID).Order("usn ASC").Find(&notes).Error; err != nil {
		return book, fmt.Errorf("finding notes for the book: %w", err)
	}
	for _, note := range notes {
		if _, err := a.DeleteNote(tx, ws, note); err != nil {
			return book, fmt.Errorf("deleting a note in the book: %w", err)
		}
	}

	nextUSN, err := incrementWorkspaceUSN(tx, ws.ID)
	if err != nil {
		return book, fmt.Errorf("incrementing workspace max_usn: %w", err)
	}

	if err := tx.Model(&book).
		Updates(map[string]any{
			"usn":     nextUSN,
			"deleted": true,
			"label":   "",
		}).Error; err != nil {
		return book, fmt.Errorf("deleting book: %w", err)
	}

	return book, nil
}

// UpdateBook updates the book, the usn and the workspace's max_usn
func (a *App) UpdateBook(tx *gorm.DB, ws database.Workspace, book database.Book, label *string) (database.Book, error) {
	if ws.ID != book.WorkspaceID {
		return book, errors.New("Not allowed")
	}
	if label != nil {
		if err := validateBookName(*label); err != nil {
			return book, err
		}
	}

	nextUSN, err := incrementWorkspaceUSN(tx, ws.ID)
	if err != nil {
		return book, fmt.Errorf("incrementing workspace max_usn: %w", err)
	}

	if label != nil {
		book.Label = *label
	}

	book.USN = nextUSN
	book.EditedOn = a.Clock.Now().UnixNano()
	book.Deleted = false

	if err := tx.Save(&book).Error; err != nil {
		return book, fmt.Errorf("updating the book: %w", err)
	}

	return book, nil
}
