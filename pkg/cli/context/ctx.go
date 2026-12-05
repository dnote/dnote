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

// Package context defines dnote context
package context

import (
	"net/http"

	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/clock"
)

// Paths contain directory definitions
type Paths struct {
	Home        string
	Config      string
	Data        string
	Cache       string
	LegacyDnote string
}

// DnoteCtx is a context holding the information of the current runtime
type DnoteCtx struct {
	Paths       Paths
	APIEndpoint string
	Version     string
	// Workspace is the name of the workspace the command runs in.
	Workspace string
	// WorkspaceSource is where the workspace was chosen: flag, env, config,
	// or default.
	WorkspaceSource string
	// WorkspaceUUID is the server workspace that the database syncs with. It
	// is empty for the default workspace.
	WorkspaceUUID string
	// DB is nil when the workspace doesn't exist and the command doesn't need it.
	DB               *database.DB
	SessionKey       string
	SessionKeyExpiry int64
	// SessionInDB is whether the session key is stored in the database rather
	// than in the shared credentials file.
	SessionInDB        bool
	Editor             string
	Clock              clock.Clock
	EnableUpgradeCheck bool
	HTTPClient         *http.Client
}

// Redact replaces private information from the context with a set of
// placeholder values.
func Redact(ctx DnoteCtx) DnoteCtx {
	var sessionKey string
	if ctx.SessionKey != "" {
		sessionKey = "1"
	} else {
		sessionKey = "0"
	}
	ctx.SessionKey = sessionKey

	return ctx
}

// InDefaultWorkspace reports whether the context is in the default workspace.
func (ctx DnoteCtx) InDefaultWorkspace() bool {
	return ctx.Workspace == "" || ctx.Workspace == DefaultWorkspace
}

// WorkspaceSuffix returns the text that commands that write add to their
// message when the workspace isn't the default one.
func (ctx DnoteCtx) WorkspaceSuffix() string {
	if ctx.InDefaultWorkspace() {
		return ""
	}

	return " (workspace: " + ctx.Workspace + ")"
}
