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

package infra

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/dnote/dnote/pkg/cli/client"
	"github.com/dnote/dnote/pkg/cli/config"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/credentials"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/dnote/dnote/pkg/validate"
)

// APITokenPrefix starts every API token.
const APITokenPrefix = "dnote_"

// WorkspaceChoice is the workspace a command runs in, and where it was chosen.
type WorkspaceChoice struct {
	Name   string
	Source string
}

// UnknownWorkspaceError is the error for a workspace that doesn't exist locally.
type UnknownWorkspaceError struct {
	Name string
}

func (e UnknownWorkspaceError) Error() string {
	return fmt.Sprintf("workspace %s doesn't exist. Add it with: dnote workspace add %s", e.Name, e.Name)
}

// ErrUnknownWorkspace returns the error for a workspace that doesn't exist locally.
func ErrUnknownWorkspace(name string) error {
	return UnknownWorkspaceError{Name: name}
}

// ValidateWorkspaceName checks that name can be a workspace name.
func ValidateWorkspaceName(name string) error {
	if !validate.WorkspaceName(name) {
		return Usagef("invalid workspace name %q. Use lowercase letters, digits, - and _, start with a letter, and use at most 64 characters", name)
	}

	return nil
}

// ChooseWorkspace returns the workspace a command runs in: the --workspace
// flag, then DNOTE_WORKSPACE, then the workspace setting, then default.
func ChooseWorkspace(paths context.Paths, flag, env, dbPath string) (WorkspaceChoice, error) {
	if dbPath != "" && (flag != "" || env != "") {
		return WorkspaceChoice{}, Usagef("--dbPath can't be used with --workspace or %s", context.WorkspaceEnv)
	}

	var ret WorkspaceChoice
	switch {
	case flag != "":
		ret = WorkspaceChoice{Name: flag, Source: context.WorkspaceFromFlag}
	case env != "":
		ret = WorkspaceChoice{Name: env, Source: context.WorkspaceFromEnv}
	case dbPath != "":
		ret = WorkspaceChoice{Name: context.DefaultWorkspace, Source: context.WorkspaceFromDefault}
	default:
		ret = WorkspaceChoice{Name: context.DefaultWorkspace, Source: context.WorkspaceFromDefault}

		cf, err := config.ReadGlobal(context.DnoteCtx{Paths: paths})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return WorkspaceChoice{}, err
		}
		if cf.Workspace != "" {
			ret = WorkspaceChoice{Name: cf.Workspace, Source: context.WorkspaceFromConfig}
		}
	}

	if err := ValidateWorkspaceName(ret.Name); err != nil {
		return WorkspaceChoice{}, err
	}

	return ret, nil
}

// WorkspaceExists reports whether the workspace exists locally.
func WorkspaceExists(paths context.Paths, name string) bool {
	if name == context.DefaultWorkspace {
		return true
	}

	ok, err := utils.FileExists(context.WorkspaceDBPath(paths, name))
	return err == nil && ok
}

// ListLocalWorkspaces returns the names of the local workspaces, default first.
func ListLocalWorkspaces(paths context.Paths) ([]string, error) {
	entries, err := os.ReadDir(context.WorkspacesDataDir(paths))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading the workspaces directory: %w", err)
	}

	var names []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() && validate.WorkspaceName(name) && name != context.DefaultWorkspace && WorkspaceExists(paths, name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	return append([]string{context.DefaultWorkspace}, names...), nil
}

// CheckWorkspaceToken returns an error if the login is an API token that
// only works in one workspace.
func CheckWorkspaceToken(ctx context.DnoteCtx, action string) error {
	if !strings.HasPrefix(ctx.SessionKey, APITokenPrefix) {
		return nil
	}

	_, err := client.GetWorkspaces(ctx)
	if client.IsForbidden(err) {
		return fmt.Errorf("%s isn't allowed with a token that only works in one workspace", action)
	} else if err != nil {
		return fmt.Errorf("checking the token: %w", err)
	}

	return nil
}

// ShareLogin saves the login of the context as the login that all
// workspaces share, if there is none yet. It shares a login from before
// workspaces, which is in the database of the default workspace. API tokens
// are not shared.
func ShareLogin(ctx context.DnoteCtx) error {
	if ctx.SessionKey == "" || strings.HasPrefix(ctx.SessionKey, APITokenPrefix) {
		return nil
	}

	if _, ok, err := credentials.Read(ctx.Paths); err != nil || ok {
		return err
	}

	return credentials.Write(ctx.Paths, credentials.Credentials{
		SessionKey:       ctx.SessionKey,
		SessionKeyExpiry: ctx.SessionKeyExpiry,
	})
}
