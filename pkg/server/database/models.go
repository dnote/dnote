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

package database

import (
	"slices"
	"strings"
	"time"
)

// Model is the base model definition
type Model struct {
	ID        int       `gorm:"primaryKey" json:"-"`
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

// Book is a model for a book
type Book struct {
	Model
	UUID   string `json:"uuid" gorm:"uniqueIndex;type:text"`
	UserID int    `json:"user_id" gorm:"index"`
	// WorkspaceID is the workspace the book and its notes belong to.
	WorkspaceID int    `json:"-" gorm:"index"`
	Label       string `json:"label" gorm:"index"`
	Notes       []Note `json:"notes" gorm:"foreignKey:BookUUID;references:UUID"`
	AddedOn     int64  `json:"added_on"`
	EditedOn    int64  `json:"edited_on"`
	USN         int    `json:"-" gorm:"index"`
	Deleted     bool   `json:"-" gorm:"default:false"`
}

// Note is a model for a note
type Note struct {
	Model
	UUID     string `json:"uuid" gorm:"index;type:text"`
	Book     Book   `json:"book" gorm:"foreignKey:BookUUID;references:UUID"`
	User     User   `json:"user"`
	UserID   int    `json:"user_id" gorm:"index"`
	BookUUID string `json:"book_uuid" gorm:"index;type:text"`
	Body     string `json:"content"`
	AddedOn  int64  `json:"added_on"`
	EditedOn int64  `json:"edited_on"`
	USN      int    `json:"-" gorm:"index"`
	Deleted  bool   `json:"-" gorm:"default:false"`
	Client   string `gorm:"index"`
}

// User is a model for a user
type User struct {
	Model
	UUID        string     `json:"uuid" gorm:"type:text;index"`
	Email       NullString `gorm:"index"`
	Password    NullString `json:"-"`
	LastLoginAt *time.Time `json:"-"`
	// MaxUSN and FullSyncBefore are no longer used. Each workspace has its
	// own. They are kept because older migrations read them.
	MaxUSN         int   `json:"-" gorm:"default:0"`
	FullSyncBefore int64 `json:"-" gorm:"default:0"`
}

// Workspace holds books and notes of a user, with its own sync state.
type Workspace struct {
	Model
	UUID           string `json:"uuid" gorm:"uniqueIndex;type:text"`
	UserID         int    `json:"-" gorm:"uniqueIndex:idx_workspaces_user_id_name"`
	Name           string `json:"name" gorm:"uniqueIndex:idx_workspaces_user_id_name"`
	MaxUSN         int    `json:"-" gorm:"default:0"`
	FullSyncBefore int64  `json:"-" gorm:"default:0"`
}

// Token is a model for a token
type Token struct {
	Model
	UserID int    `gorm:"index"`
	Value  string `gorm:"index"`
	Type   string
	UsedAt *time.Time
}

// APIToken is a token that lets a client use the API on behalf of a user.
// Only a hash of the token is stored.
type APIToken struct {
	Model
	UserID int `gorm:"index"`
	Name   string
	Hash   string `gorm:"uniqueIndex"`
	Prefix string
	// Scopes is a space-separated list of scopes, such as "read:note add:note".
	Scopes     string
	LastUsedAt *time.Time
	// ExpiresAt is when the token stops working. Nil means it never expires.
	ExpiresAt *time.Time
	// WorkspaceID is the only workspace the token works in. Nil means all.
	WorkspaceID *int `gorm:"index"`
}

// Expired reports whether the token has expired.
func (t APIToken) Expired() bool {
	return t.ExpiresAt != nil && !t.ExpiresAt.After(time.Now())
}

// ScopeList returns the token's scopes.
func (t APIToken) ScopeList() []string {
	return strings.Fields(t.Scopes)
}

// HasScopes reports whether the token has every given scope.
func (t APIToken) HasScopes(scopes ...string) bool {
	have := t.ScopeList()
	for _, s := range scopes {
		if !slices.Contains(have, s) {
			return false
		}
	}

	return true
}

// Session represents a user session
type Session struct {
	Model
	UserID     int    `gorm:"index"`
	Key        string `gorm:"index"`
	LastUsedAt time.Time
	ExpiresAt  time.Time
	UserAgent  string
	IPAddress  string
}
