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

package app

import (
	"time"

	"github.com/dnote/dnote/pkg/server/database"
	pkgErrors "github.com/pkg/errors"
	"gorm.io/gorm"
)

// BookStat is a book with the number of notes in it.
type BookStat struct {
	UUID      string
	Label     string
	NoteCount int64
}

// UserStats is a summary of a user's notes and books.
type UserStats struct {
	NoteCount      int64
	BookCount      int64
	RecentAddCount int64
	LastChangedAt  *time.Time
}

// recentPeriod is the window used for UserStats.RecentAddCount.
const recentPeriod = 30 * 24 * time.Hour

// GetUserStats returns a summary of the user's notes and books.
func (a *App) GetUserStats(userID int) (UserStats, error) {
	var ret UserStats

	if err := a.DB.Model(&database.Note{}).Where("user_id = ? AND NOT deleted", userID).Count(&ret.NoteCount).Error; err != nil {
		return ret, pkgErrors.Wrap(err, "counting notes")
	}
	if err := a.DB.Model(&database.Book{}).Where("user_id = ? AND NOT deleted", userID).Count(&ret.BookCount).Error; err != nil {
		return ret, pkgErrors.Wrap(err, "counting books")
	}

	since := a.Clock.Now().Add(-recentPeriod).UnixNano()
	if err := a.DB.Model(&database.Note{}).Where("user_id = ? AND NOT deleted AND added_on >= ?", userID, since).Count(&ret.RecentAddCount).Error; err != nil {
		return ret, pkgErrors.Wrap(err, "counting recent notes")
	}

	lastChangedAt, err := a.getLastChangedAt(userID)
	if err != nil {
		return ret, pkgErrors.Wrap(err, "getting last change")
	}
	ret.LastChangedAt = lastChangedAt

	return ret, nil
}

// GetRecentNotes returns the user's notes, newest first, skipping the first
// offset notes. If bookUUID is set, it returns only the notes in that book. It
// returns at most limit notes, or all notes if limit is 0.
func (a *App) GetRecentNotes(userID int, bookUUID string, offset, limit int) ([]database.Note, error) {
	conn := a.DB.Preload("Book").
		Where("user_id = ? AND NOT deleted", userID).
		Order("added_on DESC, id DESC")
	if bookUUID != "" {
		conn = conn.Where("book_uuid = ?", bookUUID)
	}
	if offset > 0 {
		conn = conn.Offset(offset)
	}
	if limit > 0 {
		conn = conn.Limit(limit)
	}

	ret := []database.Note{}
	if err := conn.Find(&ret).Error; err != nil {
		return nil, err
	}

	return ret, nil
}

// GetBookStats returns the user's books with their note counts, most notes
// first. It returns at most limit books, or all books if limit is 0.
func (a *App) GetBookStats(userID, limit int) ([]BookStat, error) {
	conn := a.DB.Model(&database.Book{}).
		Select("books.uuid AS uuid, books.label AS label, COUNT(notes.id) AS note_count").
		Joins("LEFT JOIN notes ON notes.book_uuid = books.uuid AND NOT notes.deleted").
		Where("books.user_id = ? AND NOT books.deleted", userID).
		Group("books.id").
		Order("note_count DESC, books.label ASC")
	if limit > 0 {
		conn = conn.Limit(limit)
	}

	ret := []BookStat{}
	if err := conn.Scan(&ret).Error; err != nil {
		return nil, err
	}

	return ret, nil
}

// getLastChangedAt returns when the user's notes or books last changed on the
// server, including deletions. It returns nil if the user has none.
func (a *App) getLastChangedAt(userID int) (*time.Time, error) {
	var ret *time.Time

	for _, model := range []interface{}{&database.Note{}, &database.Book{}} {
		var m database.Model
		err := a.DB.Model(model).Select("updated_at").Where("user_id = ?", userID).Order("updated_at DESC").Limit(1).Scan(&m).Error
		if err != nil && !pkgErrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}

		if !m.UpdatedAt.IsZero() && (ret == nil || m.UpdatedAt.After(*ret)) {
			t := m.UpdatedAt
			ret = &t
		}
	}

	return ret, nil
}
