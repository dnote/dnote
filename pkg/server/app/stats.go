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
	"errors"
	"fmt"
	"time"

	"github.com/dnote/dnote/pkg/server/database"
	"gorm.io/gorm"
)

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
		return ret, fmt.Errorf("counting notes: %w", err)
	}
	if err := a.DB.Model(&database.Book{}).Where("user_id = ? AND NOT deleted", userID).Count(&ret.BookCount).Error; err != nil {
		return ret, fmt.Errorf("counting books: %w", err)
	}

	since := a.Clock.Now().Add(-recentPeriod).UnixNano()
	if err := a.DB.Model(&database.Note{}).Where("user_id = ? AND NOT deleted AND added_on >= ?", userID, since).Count(&ret.RecentAddCount).Error; err != nil {
		return ret, fmt.Errorf("counting recent notes: %w", err)
	}

	lastChangedAt, err := a.getLastChangedAt(userID)
	if err != nil {
		return ret, fmt.Errorf("getting last change: %w", err)
	}
	ret.LastChangedAt = lastChangedAt

	return ret, nil
}

// getLastChangedAt returns when the user's notes or books last changed on the
// server, including deletions. It returns nil if the user has none.
func (a *App) getLastChangedAt(userID int) (*time.Time, error) {
	var ret *time.Time

	for _, model := range []interface{}{&database.Note{}, &database.Book{}} {
		var m database.Model
		err := a.DB.Model(model).Select("updated_at").Where("user_id = ?", userID).Order("updated_at DESC").Limit(1).Scan(&m).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}

		if !m.UpdatedAt.IsZero() && (ret == nil || m.UpdatedAt.After(*ret)) {
			t := m.UpdatedAt
			ret = &t
		}
	}

	return ret, nil
}
