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

package view

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/dnote/dnote/pkg/cli/config"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/migrate"
)

// aboutData is the data for the about page.
type aboutData struct {
	Workspace  string
	DBPath     string
	DBSize     int64
	ConfigPath string

	Version            string
	Schema             int
	LatestSchema       int
	RemoteSchema       int
	LatestRemoteSchema int
	LastUpgradeCheck   int64

	Editor       string
	APIEndpoint  string
	UpgradeCheck bool

	SignedIn      bool
	SessionExpiry int64
	LastSync      int64
	LastMaxUSN    int

	Books        int
	Notes        int
	DirtyBooks   int
	DirtyNotes   int
	DeletedBooks int
	DeletedNotes int
}

var aboutTmpl = newPageTmpl(`<h1>About</h1>
<h2>Files</h2>
<dl class="fields">
<dt>workspace</dt><dd class="mono">{{.Workspace}}</dd>
<dt>database</dt><dd class="mono">{{.DBPath}}</dd>
<dt>database size</dt><dd>{{.DBSize}} bytes</dd>
<dt>config</dt><dd class="mono">{{.ConfigPath}}</dd>
</dl>
<h2>Version</h2>
<dl class="fields">
<dt>version</dt><dd class="mono">{{.Version}}</dd>
<dt>schema</dt><dd class="mono">{{.Schema}} <span class="muted">of {{.LatestSchema}}</span></dd>
<dt>remote schema</dt><dd class="mono">{{.RemoteSchema}} <span class="muted">of {{.LatestRemoteSchema}}</span></dd>
<dt>last upgrade check</dt><dd>{{unixTime .LastUpgradeCheck}}</dd>
</dl>
<h2>Config</h2>
<dl class="fields">
<dt>editor</dt><dd class="mono">{{.Editor}}</dd>
<dt>apiEndpoint</dt><dd class="mono">{{.APIEndpoint}}</dd>
<dt>enableUpgradeCheck</dt><dd class="mono">{{.UpgradeCheck}}</dd>
</dl>
<h2>Sync</h2>
<dl class="fields">
<dt>signed in</dt><dd>{{if .SignedIn}}yes <span class="muted">until {{unixTime .SessionExpiry}}</span>{{else}}no{{end}}</dd>
<dt>last sync</dt><dd>{{unixTime .LastSync}}</dd>
<dt>last max usn</dt><dd class="mono">{{.LastMaxUSN}}</dd>
<dt>unsynced changes</dt><dd>{{.DirtyBooks}} books · {{.DirtyNotes}} notes</dd>
<dt>unsynced deletes</dt><dd>{{.DeletedBooks}} books · {{.DeletedNotes}} notes</dd>
</dl>
<h2>Counts</h2>
<dl class="fields">
<dt>books</dt><dd>{{.Books}}</dd>
<dt>notes</dt><dd>{{.Notes}}</dd>
</dl>`)

// unixTime formats a unix timestamp in seconds, or "never" if it is zero.
func unixTime(sec int64) string {
	if sec == 0 {
		return "never"
	}

	return time.Unix(sec, 0).Format("Jan 2, 2006 3:04:05pm MST")
}

// getSystemInt scans an integer system value into dest, leaving it as is if
// the key is missing.
func getSystemInt(ctx context.DnoteCtx, key string, dest any) error {
	err := ctx.DB.QueryRow("SELECT value FROM system WHERE key = ?", key).Scan(dest)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("querying %s: %w", key, err)
	}

	return nil
}

// getAbout returns the data for the about page.
func getAbout(ctx context.DnoteCtx) (aboutData, error) {
	workspace := ctx.Workspace
	if workspace == "" {
		workspace = context.DefaultWorkspace
	}

	d := aboutData{
		Workspace:          workspace,
		DBPath:             ctx.DB.Filepath,
		ConfigPath:         config.GetPath(ctx),
		Version:            ctx.Version,
		LatestSchema:       len(migrate.LocalSequence),
		LatestRemoteSchema: len(migrate.RemoteSequence),
		Editor:             ctx.Editor,
		APIEndpoint:        ctx.APIEndpoint,
		UpgradeCheck:       ctx.EnableUpgradeCheck,
		SignedIn:           ctx.SessionKey != "" && ctx.SessionKeyExpiry > ctx.Clock.Now().Unix(),
		SessionExpiry:      ctx.SessionKeyExpiry,
	}

	if info, err := os.Stat(d.DBPath); err == nil {
		d.DBSize = info.Size()
	}

	systemInts := []struct {
		key  string
		dest any
	}{
		{consts.SystemSchema, &d.Schema},
		{consts.SystemRemoteSchema, &d.RemoteSchema},
		{consts.SystemLastUpgrade, &d.LastUpgradeCheck},
		{consts.SystemLastSyncAt, &d.LastSync},
		{consts.SystemLastMaxUSN, &d.LastMaxUSN},
	}
	for _, s := range systemInts {
		if err := getSystemInt(ctx, s.key, s.dest); err != nil {
			return d, err
		}
	}

	err := ctx.DB.QueryRow(`SELECT
		(SELECT count(*) FROM books WHERE deleted = false),
		(SELECT count(*) FROM notes WHERE deleted = false),
		(SELECT count(*) FROM books WHERE dirty AND deleted = false),
		(SELECT count(*) FROM notes WHERE dirty AND deleted = false),
		(SELECT count(*) FROM books WHERE dirty AND deleted = true),
		(SELECT count(*) FROM notes WHERE dirty AND deleted = true)`).
		Scan(&d.Books, &d.Notes, &d.DirtyBooks, &d.DirtyNotes, &d.DeletedBooks, &d.DeletedNotes)
	if err != nil {
		return d, fmt.Errorf("counting books and notes: %w", err)
	}

	return d, nil
}

// renderAbout writes the page with the database, config, and sync status.
func renderAbout(ctx context.DnoteCtx, w io.Writer, r *http.Request) error {
	d, err := getAbout(ctx)
	if err != nil {
		return err
	}

	return aboutTmpl.Execute(w, layoutData{Title: "About", Page: d})
}
