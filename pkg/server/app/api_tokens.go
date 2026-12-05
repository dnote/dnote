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
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dnote/dnote/pkg/server/database"
)

// APITokenPrefix starts every API token.
const APITokenPrefix = "dnote_"

// apiTokenNameMaxLength is the maximum number of runes in an API token name.
const apiTokenNameMaxLength = 100

// apiTokenDisplayLength is the number of leading characters of a token kept to identify it.
const apiTokenDisplayLength = len(APITokenPrefix) + 6

// APITokenMaxCount is the maximum number of API tokens a user can have.
const APITokenMaxCount = 50

// APITokenMaxExpiryDays is the longest an API token can last before it expires.
const APITokenMaxExpiryDays = 3650

// HashAPIToken returns the hash of the token that is stored in the database.
func HashAPIToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// normalizeScopes validates the scopes and returns them without duplicates, in
// the order of database.APITokenScopes.
func normalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, ErrAPITokenScopeRequired
	}

	for _, s := range scopes {
		if !slices.Contains(database.APITokenScopes, s) {
			return nil, ErrInvalidAPITokenScope
		}
	}

	var ret []string
	for _, s := range database.APITokenScopes {
		if slices.Contains(scopes, s) {
			ret = append(ret, s)
		}
	}

	return ret, nil
}

// CreateAPIToken creates an API token for the user that expires after the
// given number of days, or never if it is 0. If workspaceUUID is not empty,
// the token only works in that workspace. It returns the saved token and its
// value, which is not stored and cannot be retrieved later.
func (a *App) CreateAPIToken(userID int, name string, scopes []string, expiresInDays int, workspaceUUID string) (database.APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return database.APIToken{}, "", ErrAPITokenNameRequired
	}
	if utf8.RuneCountInString(name) > apiTokenNameMaxLength {
		return database.APIToken{}, "", ErrAPITokenNameTooLong
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return database.APIToken{}, "", ErrInvalidAPITokenName
	}
	scopes, err := normalizeScopes(scopes)
	if err != nil {
		return database.APIToken{}, "", err
	}

	if expiresInDays < 0 || expiresInDays > APITokenMaxExpiryDays {
		return database.APIToken{}, "", ErrInvalidAPITokenExpiry
	}
	var expiresAt *time.Time
	if expiresInDays > 0 {
		t := time.Now().AddDate(0, 0, expiresInDays)
		expiresAt = &t
	}

	var workspaceID *int
	if workspaceUUID != "" {
		ws, err := a.GetWorkspace(userID, workspaceUUID)
		if err != nil {
			return database.APIToken{}, "", err
		}
		workspaceID = &ws.ID
	}

	count, err := a.CountAPITokens(userID)
	if err != nil {
		return database.APIToken{}, "", err
	}
	if count >= APITokenMaxCount {
		return database.APIToken{}, "", ErrAPITokenLimitReached
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return database.APIToken{}, "", fmt.Errorf("reading random bytes: %w", err)
	}
	value := APITokenPrefix + base64.RawURLEncoding.EncodeToString(b)

	token := database.APIToken{
		UserID:      userID,
		Name:        name,
		Hash:        HashAPIToken(value),
		Prefix:      value[:apiTokenDisplayLength],
		Scopes:      strings.Join(scopes, " "),
		ExpiresAt:   expiresAt,
		WorkspaceID: workspaceID,
	}
	if err := a.DB.Create(&token).Error; err != nil {
		return database.APIToken{}, "", fmt.Errorf("saving API token: %w", err)
	}

	return token, value, nil
}

// CountAPITokens returns the number of API tokens the user has.
func (a *App) CountAPITokens(userID int) (int, error) {
	var count int64
	if err := a.DB.Model(&database.APIToken{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		return 0, fmt.Errorf("counting API tokens: %w", err)
	}

	return int(count), nil
}

// ListAPITokens returns the user's API tokens, newest first.
func (a *App) ListAPITokens(userID int) ([]database.APIToken, error) {
	var tokens []database.APIToken
	if err := a.DB.Where("user_id = ?", userID).Order("created_at DESC, id DESC").Find(&tokens).Error; err != nil {
		return nil, fmt.Errorf("finding API tokens: %w", err)
	}

	return tokens, nil
}

// DeleteAPIToken deletes the user's API token with the given id. It returns
// ErrNotFound if the user has no such token.
func (a *App) DeleteAPIToken(userID, tokenID int) error {
	res := a.DB.Where("id = ? AND user_id = ?", tokenID, userID).Delete(&database.APIToken{})
	if res.Error != nil {
		return fmt.Errorf("deleting API token: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}

	return nil
}
