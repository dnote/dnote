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

// CreateBook creates a book with the next usn and updates the user's max_usn
func (a *App) CreateBook(user database.User, name string) (database.Book, error) {
	if err := validateBookName(name); err != nil {
		return database.Book{}, err
	}
	if _, ok, err := a.GetUserBookByLabel(user.ID, name); err != nil {
		return database.Book{}, fmt.Errorf("checking duplicate: %w", err)
	} else if ok {
		return database.Book{}, ErrDuplicateBook
	}

	uuid, err := helpers.GenUUID()
	if err != nil {
		return database.Book{}, err
	}

	book := database.Book{
		UUID:    uuid,
		UserID:  user.ID,
		Label:   name,
		AddedOn: a.Clock.Now().UnixNano(),
	}

	err = a.DB.Transaction(func(tx *gorm.DB) error {
		nextUSN, err := incrementUserUSN(tx, user.ID)
		if err != nil {
			return fmt.Errorf("incrementing user max_usn: %w", err)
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

// GetUserBookByLabel finds the user's book with the given label.
func (a *App) GetUserBookByLabel(userID int, label string) (database.Book, bool, error) {
	var book database.Book
	err := a.DB.Where("user_id = ? AND label = ? AND NOT deleted", userID, label).First(&book).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return book, false, nil
	} else if err != nil {
		return book, false, fmt.Errorf("finding book: %w", err)
	}

	return book, true, nil
}

// likeEscaper escapes the LIKE wildcards in a pattern.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// GetBooks returns the user's books ordered by label. If name is not empty,
// it returns only the books whose label contains it.
func (a *App) GetBooks(userID int, name string) ([]database.Book, error) {
	conn := a.DB.Where("user_id = ? AND NOT deleted", userID).Order("label ASC")
	if name != "" {
		part := "%" + likeEscaper.Replace(strings.ToLower(name)) + "%"
		conn = conn.Where(`LOWER(label) LIKE ? ESCAPE '\'`, part)
	}

	var books []database.Book
	if err := conn.Find(&books).Error; err != nil {
		return nil, fmt.Errorf("finding books: %w", err)
	}

	return books, nil
}

// getUserBook finds the user's book by uuid.
func getUserBook(db *gorm.DB, userID int, uuid string) (database.Book, error) {
	var book database.Book
	err := db.Where("uuid = ? AND user_id = ?", uuid, userID).First(&book).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return book, ErrNotFound
	} else if err != nil {
		return book, fmt.Errorf("finding book %s: %w", uuid, err)
	}

	return book, nil
}

// GetUserBook finds the user's book by uuid.
func (a *App) GetUserBook(tx *gorm.DB, user database.User, uuid string) (database.Book, error) {
	return getUserBook(tx, user.ID, uuid)
}

// DeleteBook marks a book and its notes deleted with the next usns and updates the user's max_usn
func (a *App) DeleteBook(tx *gorm.DB, user database.User, book database.Book) (database.Book, error) {
	if user.ID != book.UserID {
		return book, errors.New("Not allowed")
	}

	var notes []database.Note
	if err := tx.Where("book_uuid = ? AND NOT deleted", book.UUID).Order("usn ASC").Find(&notes).Error; err != nil {
		return book, fmt.Errorf("finding notes for the book: %w", err)
	}
	for _, note := range notes {
		if _, err := a.DeleteNote(tx, user, note); err != nil {
			return book, fmt.Errorf("deleting a note in the book: %w", err)
		}
	}

	nextUSN, err := incrementUserUSN(tx, user.ID)
	if err != nil {
		return book, fmt.Errorf("incrementing user max_usn: %w", err)
	}

	if err := tx.Model(&book).
		Updates(map[string]interface{}{
			"usn":     nextUSN,
			"deleted": true,
			"label":   "",
		}).Error; err != nil {
		return book, fmt.Errorf("deleting book: %w", err)
	}

	return book, nil
}

// UpdateBook updaates the book, the usn and the user's max_usn
func (a *App) UpdateBook(tx *gorm.DB, user database.User, book database.Book, label *string) (database.Book, error) {
	if user.ID != book.UserID {
		return book, errors.New("Not allowed")
	}
	if label != nil {
		if err := validateBookName(*label); err != nil {
			return book, err
		}
	}

	nextUSN, err := incrementUserUSN(tx, user.ID)
	if err != nil {
		return book, fmt.Errorf("incrementing user max_usn: %w", err)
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
