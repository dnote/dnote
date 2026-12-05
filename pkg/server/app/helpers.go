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
	"fmt"
	"time"

	"github.com/dnote/dnote/pkg/server/database"
	"gorm.io/gorm"
)

// incrementWorkspaceUSN increments the given workspace's max_usn by 1
// and returns the new, incremented max_usn
func incrementWorkspaceUSN(tx *gorm.DB, workspaceID int) (int, error) {
	// First, get the current max_usn to detect transition from empty server
	var ws database.Workspace
	if err := tx.Select("max_usn, full_sync_before").Where("id = ?", workspaceID).First(&ws).Error; err != nil {
		return 0, fmt.Errorf("getting current workspace state: %w", err)
	}

	// If transitioning from empty server (MaxUSN=0) to non-empty (MaxUSN=1),
	// set full_sync_before to current timestamp to force all other clients to full sync
	if ws.MaxUSN == 0 && ws.FullSyncBefore == 0 {
		currentTime := time.Now().Unix()
		if err := tx.Table("workspaces").Where("id = ?", workspaceID).Update("full_sync_before", currentTime).Error; err != nil {
			return 0, fmt.Errorf("setting full_sync_before on empty server transition: %w", err)
		}
	}

	if err := tx.Table("workspaces").Where("id = ?", workspaceID).Update("max_usn", gorm.Expr("max_usn + 1")).Error; err != nil {
		return 0, fmt.Errorf("incrementing workspace max_usn: %w", err)
	}

	if err := tx.Select("max_usn").Where("id = ?", workspaceID).First(&ws).Error; err != nil {
		return 0, fmt.Errorf("getting the updated workspace max_usn: %w", err)
	}

	return ws.MaxUSN, nil
}
