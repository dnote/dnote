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

	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"github.com/dnote/dnote/pkg/validate"
	"gorm.io/gorm"
)

// GetWorkspaces returns the user's workspaces ordered by name.
func (a *App) GetWorkspaces(userID int) ([]database.Workspace, error) {
	if _, err := database.DefaultWorkspace(a.DB, userID); err != nil {
		return nil, err
	}

	var ret []database.Workspace
	if err := a.DB.Where("user_id = ?", userID).Order("name ASC").Find(&ret).Error; err != nil {
		return nil, fmt.Errorf("finding workspaces: %w", err)
	}

	return ret, nil
}

// GetWorkspace finds the user's workspace by uuid.
func (a *App) GetWorkspace(userID int, uuid string) (database.Workspace, error) {
	var ws database.Workspace
	err := a.DB.Where("user_id = ? AND uuid = ?", userID, uuid).First(&ws).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ws, ErrWorkspaceNotFound
	} else if err != nil {
		return ws, fmt.Errorf("finding workspace: %w", err)
	}

	return ws, nil
}

// GetWorkspaceByName finds the user's workspace by name.
func (a *App) GetWorkspaceByName(userID int, name string) (database.Workspace, error) {
	if name == database.DefaultWorkspaceName {
		return database.DefaultWorkspace(a.DB, userID)
	}

	var ws database.Workspace
	err := a.DB.Where("user_id = ? AND name = ?", userID, name).First(&ws).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ws, ErrWorkspaceNotFound
	} else if err != nil {
		return ws, fmt.Errorf("finding workspace: %w", err)
	}

	return ws, nil
}

// ResolveWorkspace returns the workspace that a request acts in. uuid is the
// workspace the request asks for. If it is empty, the request acts in the
// token's workspace, or else in the default workspace. token is nil for
// requests that don't use an API token.
func (a *App) ResolveWorkspace(user database.User, token *database.APIToken, uuid string) (database.Workspace, error) {
	if token != nil && token.WorkspaceID != nil {
		var ws database.Workspace
		if err := a.DB.Where("id = ? AND user_id = ?", *token.WorkspaceID, user.ID).First(&ws).Error; err != nil {
			return ws, fmt.Errorf("finding the token's workspace: %w", err)
		}
		if uuid != "" && uuid != ws.UUID {
			return database.Workspace{}, ErrWorkspaceToken
		}

		return ws, nil
	}

	if uuid == "" {
		return database.DefaultWorkspace(a.DB, user.ID)
	}
	if !helpers.ValidateUUID(uuid) {
		return database.Workspace{}, ErrWorkspaceNotFound
	}

	return a.GetWorkspace(user.ID, uuid)
}

// CreateWorkspace creates a workspace for the user.
func (a *App) CreateWorkspace(userID int, name string) (database.Workspace, error) {
	if !validate.WorkspaceName(name) {
		return database.Workspace{}, ErrInvalidWorkspaceName
	}
	if _, err := a.GetWorkspaceByName(userID, name); err == nil {
		return database.Workspace{}, ErrDuplicateWorkspace
	} else if !errors.Is(err, ErrWorkspaceNotFound) {
		return database.Workspace{}, err
	}

	uuid, err := helpers.GenUUID()
	if err != nil {
		return database.Workspace{}, err
	}

	ws := database.Workspace{UUID: uuid, UserID: userID, Name: name}
	if err := a.DB.Create(&ws).Error; err != nil {
		return database.Workspace{}, fmt.Errorf("creating workspace: %w", err)
	}

	return ws, nil
}

// DeleteWorkspace removes the user's workspace with its books, notes, and the
// API tokens limited to it. Unless force is true, it refuses a workspace that
// has books.
func (a *App) DeleteWorkspace(userID int, uuid string, force bool) (database.Workspace, error) {
	ws, err := a.GetWorkspace(userID, uuid)
	if err != nil {
		return ws, err
	}
	if ws.Name == database.DefaultWorkspaceName {
		return ws, ErrRemoveDefaultWorkspace
	}

	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if !force {
			var count int64
			if err := tx.Model(&database.Book{}).Where("workspace_id = ? AND NOT deleted", ws.ID).Count(&count).Error; err != nil {
				return fmt.Errorf("counting books: %w", err)
			}
			if count > 0 {
				return ErrWorkspaceNotEmpty
			}
		}

		if err := tx.Where("book_uuid IN (?)", inWorkspace(tx, ws)).Delete(&database.Note{}).Error; err != nil {
			return fmt.Errorf("deleting notes: %w", err)
		}
		if err := tx.Where("workspace_id = ?", ws.ID).Delete(&database.Book{}).Error; err != nil {
			return fmt.Errorf("deleting books: %w", err)
		}
		if err := tx.Where("workspace_id = ?", ws.ID).Delete(&database.APIToken{}).Error; err != nil {
			return fmt.Errorf("deleting API tokens: %w", err)
		}
		if err := tx.Delete(&ws).Error; err != nil {
			return fmt.Errorf("deleting workspace: %w", err)
		}

		return nil
	})
	if err != nil {
		return ws, err
	}

	return ws, nil
}
