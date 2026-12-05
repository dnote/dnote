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

package context

import (
	"path/filepath"

	"github.com/dnote/dnote/pkg/cli/consts"
)

// DefaultWorkspace is the name of the workspace used when none is chosen.
const DefaultWorkspace = "default"

// Places a workspace can be chosen from, highest first.
const (
	WorkspaceFromFlag    = "flag"
	WorkspaceFromEnv     = "env"
	WorkspaceFromConfig  = "config"
	WorkspaceFromDefault = "default"
)

// WorkspaceEnv is the environment variable that chooses the workspace.
const WorkspaceEnv = "DNOTE_WORKSPACE"

// workspacesDirName is the directory that has the files of the workspaces
// other than the default one.
const workspacesDirName = "workspaces"

// WorkspacesDataDir returns the directory that has a directory for each
// workspace other than the default one.
func WorkspacesDataDir(paths Paths) string {
	return filepath.Join(paths.Data, consts.DnoteDirName, workspacesDirName)
}

// WorkspaceDBPath returns the database path of a workspace other than the
// default one.
func WorkspaceDBPath(paths Paths, name string) string {
	return filepath.Join(WorkspacesDataDir(paths), name, consts.DnoteDBFileName)
}

// WorkspaceConfigPath returns the settings file of a workspace other than the
// default one.
func WorkspaceConfigPath(paths Paths, name string) string {
	return filepath.Join(paths.Config, consts.DnoteDirName, workspacesDirName, name+".yaml")
}

// CredentialsPath returns the file with the login that all workspaces share.
func CredentialsPath(paths Paths) string {
	return filepath.Join(paths.Data, consts.DnoteDirName, consts.CredentialsFilename)
}
