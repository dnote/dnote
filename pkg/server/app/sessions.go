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
	"time"

	"github.com/dnote/dnote/pkg/server/crypt"
	"github.com/dnote/dnote/pkg/server/database"
	"gorm.io/gorm"
)

// CreateSession returns a new session for the user of the given id
func (a *App) CreateSession(userID int, userAgent, ipAddress string) (database.Session, error) {
	key, err := crypt.GetRandomStr(32)
	if err != nil {
		return database.Session{}, fmt.Errorf("generating key: %w", err)
	}

	session := database.Session{
		UserID:     userID,
		Key:        key,
		LastUsedAt: time.Now(),
		ExpiresAt:  time.Now().Add(24 * 100 * time.Hour),
		UserAgent:  userAgent,
		IPAddress:  ipAddress,
	}

	if err := a.DB.Save(&session).Error; err != nil {
		return database.Session{}, fmt.Errorf("saving session: %w", err)
	}

	return session, nil
}

// DeleteUserSessions deletes all existing sessions for the given user. It effectively
// invalidates all existing sessions.
func (a *App) DeleteUserSessions(db *gorm.DB, userID int) error {
	if err := db.Where("user_id = ?", userID).Delete(&database.Session{}).Error; err != nil {
		return fmt.Errorf("deleting sessions: %w", err)
	}

	return nil
}

// DeleteOtherSessions deletes the user's sessions except the one with the given key.
func (a *App) DeleteOtherSessions(db *gorm.DB, userID int, keepKey string) error {
	if err := db.Where("user_id = ? AND key <> ?", userID, keepKey).Delete(&database.Session{}).Error; err != nil {
		return fmt.Errorf("deleting other sessions: %w", err)
	}

	return nil
}

// DeleteSession deletes the session that match the given info
func (a *App) DeleteSession(sessionKey string) error {
	if err := a.DB.Where("key = ?", sessionKey).Delete(&database.Session{}).Error; err != nil {
		return fmt.Errorf("deleting the session: %w", err)
	}

	return nil
}

// ListSessions returns the user's unexpired sessions, most recently used first.
func (a *App) ListSessions(userID int) ([]database.Session, error) {
	var sessions []database.Session
	if err := a.DB.Where("user_id = ? AND expires_at > ?", userID, time.Now()).
		Order("last_used_at DESC, id DESC").
		Find(&sessions).Error; err != nil {
		return nil, fmt.Errorf("finding sessions: %w", err)
	}

	return sessions, nil
}

// DeleteUserSession deletes the user's session with the given id and returns it.
func (a *App) DeleteUserSession(userID, sessionID int) (database.Session, error) {
	var session database.Session
	err := a.DB.Where("id = ? AND user_id = ?", sessionID, userID).First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return session, ErrNotFound
	} else if err != nil {
		return session, fmt.Errorf("finding session: %w", err)
	}

	if err := a.DB.Delete(&session).Error; err != nil {
		return session, fmt.Errorf("deleting session: %w", err)
	}

	return session, nil
}
