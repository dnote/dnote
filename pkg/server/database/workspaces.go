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

package database

import (
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DefaultWorkspaceName is the name of the workspace every user has.
const DefaultWorkspaceName = "default"

// DefaultWorkspace returns the user's default workspace, creating it if it
// doesn't exist yet.
func DefaultWorkspace(db *gorm.DB, userID int) (Workspace, error) {
	db = db.Session(&gorm.Session{NewDB: true})

	ws := Workspace{UUID: uuid.NewString(), UserID: userID, Name: DefaultWorkspaceName}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&ws).Error; err != nil {
		return Workspace{}, fmt.Errorf("creating the default workspace: %w", err)
	}

	var ret Workspace
	if err := db.Where("user_id = ? AND name = ?", userID, DefaultWorkspaceName).First(&ret).Error; err != nil {
		return Workspace{}, fmt.Errorf("finding the default workspace: %w", err)
	}

	return ret, nil
}

// BeforeCreate puts a book without a workspace in the user's default workspace.
func (b *Book) BeforeCreate(tx *gorm.DB) error {
	if b.WorkspaceID != 0 {
		return nil
	}

	ws, err := DefaultWorkspace(tx, b.UserID)
	if err != nil {
		return err
	}
	b.WorkspaceID = ws.ID

	return nil
}
