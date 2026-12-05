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

package controllers

import (
	"fmt"
	"net/http"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/types"
	"github.com/gorilla/mux"
)

// Workspaces is a controller for workspaces.
type Workspaces struct {
	app *app.App
}

// NewWorkspaces creates a new Workspaces controller.
func NewWorkspaces(app *app.App) *Workspaces {
	return &Workspaces{app: app}
}

func presentWorkspace(ws database.Workspace) types.Workspace {
	return types.Workspace{UUID: ws.UUID, Name: ws.Name}
}

// checkWorkspaceToken refuses tokens that only work in one workspace.
func checkWorkspaceToken(token *database.APIToken) error {
	if token != nil && token.WorkspaceID != nil {
		return app.ErrWorkspaceToken
	}

	return nil
}

// listWorkspacesParams is the query of GET /v3/workspaces.
type listWorkspacesParams struct{}

// listWorkspaces runs GET /v3/workspaces.
func listWorkspaces(a *app.App, user database.User, token *database.APIToken, p listWorkspacesParams) (types.GetWorkspacesResp, error) {
	if err := checkWorkspaceToken(token); err != nil {
		return types.GetWorkspacesResp{}, err
	}

	workspaces, err := a.GetWorkspaces(user.ID)
	if err != nil {
		return types.GetWorkspacesResp{}, fmt.Errorf("getting workspaces: %w", err)
	}

	ret := types.GetWorkspacesResp{Workspaces: []types.Workspace{}}
	for _, ws := range workspaces {
		ret.Workspaces = append(ret.Workspaces, presentWorkspace(ws))
	}

	return ret, nil
}

// V3Index lists the user's workspaces.
func (c *Workspaces) V3Index(w http.ResponseWriter, r *http.Request) {
	respondUserAPI(w, r, c.app, http.StatusOK, listWorkspacesParams{}, listWorkspaces)
}

type createWorkspacePayload struct {
	Name string `schema:"name" json:"name"`
}

// createWorkspace runs POST /v3/workspaces.
func createWorkspace(a *app.App, user database.User, token *database.APIToken, p createWorkspacePayload) (types.WorkspaceResp, error) {
	if err := checkWorkspaceToken(token); err != nil {
		return types.WorkspaceResp{}, err
	}

	ws, err := a.CreateWorkspace(user.ID, p.Name)
	if err != nil {
		return types.WorkspaceResp{}, err
	}

	return types.WorkspaceResp{Workspace: presentWorkspace(ws)}, nil
}

// V3Create creates a workspace.
func (c *Workspaces) V3Create(w http.ResponseWriter, r *http.Request) {
	var p createWorkspacePayload
	if err := parseRequestData(r, &p); err != nil {
		handleJSONError(w, fmt.Errorf("parsing request payload: %w", err), "creating a workspace")
		return
	}

	respondUserAPI(w, r, c.app, http.StatusCreated, p, createWorkspace)
}

// deleteWorkspaceParams is the path and query of DELETE /v3/workspaces/{workspaceUUID}.
type deleteWorkspaceParams struct {
	UUID  string `json:"uuid"`
	Force bool   `json:"force"`
}

// deleteWorkspace runs DELETE /v3/workspaces/{workspaceUUID}.
func deleteWorkspace(a *app.App, user database.User, token *database.APIToken, p deleteWorkspaceParams) (types.WorkspaceResp, error) {
	if err := checkWorkspaceToken(token); err != nil {
		return types.WorkspaceResp{}, err
	}

	ws, err := a.DeleteWorkspace(user.ID, p.UUID, p.Force)
	if err != nil {
		return types.WorkspaceResp{}, err
	}

	return types.WorkspaceResp{Workspace: presentWorkspace(ws)}, nil
}

// V3Delete removes a workspace.
func (c *Workspaces) V3Delete(w http.ResponseWriter, r *http.Request) {
	p := deleteWorkspaceParams{
		UUID:  mux.Vars(r)["workspaceUUID"],
		Force: r.URL.Query().Get("force") == "true",
	}

	respondUserAPI(w, r, c.app, http.StatusOK, p, deleteWorkspace)
}
