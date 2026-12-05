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

package types

// Workspace is a workspace in the responses of /v3/workspaces.
type Workspace struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// GetWorkspacesResp is the response from GET /v3/workspaces.
type GetWorkspacesResp struct {
	Workspaces []Workspace `json:"workspaces"`
}

// WorkspaceResp is the response from POST and DELETE /v3/workspaces.
type WorkspaceResp struct {
	Workspace Workspace `json:"workspace"`
}
