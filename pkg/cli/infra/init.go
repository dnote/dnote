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

// Package infra provides operations and definitions for the
// local infrastructure for Dnote
package infra

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/dnote/dnote/pkg/cli/client"
	"github.com/dnote/dnote/pkg/cli/config"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/credentials"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/migrate"
	"github.com/dnote/dnote/pkg/cli/utils"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/dirs"
	"github.com/spf13/cobra"
)

const (
	// DefaultAPIEndpoint is the default API endpoint used when none is configured
	DefaultAPIEndpoint = "http://localhost:3001/api"
)

// RunEFunc is a function type of dnote commands
type RunEFunc func(*cobra.Command, []string) error

// UsageError is an error for invalid arguments or flags
type UsageError struct{ msg string }

func (e UsageError) Error() string { return e.msg }

// Usagef returns a UsageError with the formatted message
func Usagef(format string, v ...any) error {
	return UsageError{msg: fmt.Sprintf(format, v...)}
}

// IsUsageError reports whether err, or the error it wraps, is a UsageError
func IsUsageError(err error) bool {
	var uErr UsageError
	return errors.As(err, &uErr)
}

func checkLegacyDBPath() (string, bool) {
	legacyDnoteDir := getLegacyDnotePath(dirs.Home)
	ok, err := utils.FileExists(legacyDnoteDir)
	if ok {
		return legacyDnoteDir, true
	}

	if err != nil {
		log.Error(fmt.Errorf("checking legacy dnote directory at %s: %w", legacyDnoteDir, err).Error())
	}

	return "", false
}

// workspaceDBPath returns the database path of the workspace.
func workspaceDBPath(paths context.Paths, workspace string) string {
	if workspace != "" && workspace != context.DefaultWorkspace {
		return context.WorkspaceDBPath(paths, workspace)
	}

	legacyDnoteDir, ok := checkLegacyDBPath()
	if ok {
		return fmt.Sprintf("%s/%s", legacyDnoteDir, consts.DnoteDBFileName)
	}

	return fmt.Sprintf("%s/%s/%s", paths.Data, consts.DnoteDirName, consts.DnoteDBFileName)
}

// NewPaths returns the standard paths of dnote files.
func NewPaths() context.Paths {
	return context.Paths{
		Home:        dirs.Home,
		Config:      dirs.ConfigHome,
		Data:        dirs.DataHome,
		Cache:       dirs.CacheHome,
		LegacyDnote: getLegacyDnotePath(dirs.Home),
	}
}

// InitParams are the parameters of Init.
type InitParams struct {
	Version string
	// APIEndpoint is used when creating a new config file.
	APIEndpoint string
	// DBPath is the database to use instead of the workspace's.
	DBPath    string
	Workspace WorkspaceChoice
	// AllowMissing lets a command run without a database if the workspace
	// doesn't exist.
	AllowMissing bool
}

// Init initializes the Dnote environment and returns a new dnote context
func Init(p InitParams) (*context.DnoteCtx, error) {
	ctx := context.DnoteCtx{
		Paths:           NewPaths(),
		Version:         p.Version,
		Workspace:       p.Workspace.Name,
		WorkspaceSource: p.Workspace.Source,
	}

	if err := initFiles(ctx, p.APIEndpoint); err != nil {
		return nil, fmt.Errorf("initializing files: %w", err)
	}

	if p.DBPath == "" && !ctx.InDefaultWorkspace() && !WorkspaceExists(ctx.Paths, ctx.Workspace) {
		if !p.AllowMissing {
			return nil, ErrUnknownWorkspace(ctx.Workspace)
		}

		ret, err := setupCtx(ctx)
		if err != nil {
			return nil, fmt.Errorf("setting up the context: %w", err)
		}
		return &ret, nil
	}

	ret, err := openDB(ctx, p.DBPath)
	if err != nil {
		return nil, err
	}

	log.Debug("context: %+v\n", context.Redact(ret))

	return &ret, nil
}

// OpenWorkspace returns a context for the named workspace, like the one Init
// returns for the workspace a command runs in. It creates the workspace's
// database if it doesn't exist.
func OpenWorkspace(base context.DnoteCtx, name string) (context.DnoteCtx, error) {
	ctx := context.DnoteCtx{
		Paths:           base.Paths,
		Version:         base.Version,
		Workspace:       name,
		WorkspaceSource: base.WorkspaceSource,
	}

	if name != context.DefaultWorkspace {
		if err := os.MkdirAll(filepath.Dir(context.WorkspaceDBPath(ctx.Paths, name)), 0755); err != nil {
			return ctx, fmt.Errorf("creating the workspace directory: %w", err)
		}
	}

	return openDB(ctx, "")
}

// openDB opens and migrates the database of ctx.Workspace, or the one at
// customPath, and returns the context with it.
func openDB(ctx context.DnoteCtx, customPath string) (context.DnoteCtx, error) {
	dbPath := customPath
	if dbPath == "" {
		dbPath = workspaceDBPath(ctx.Paths, ctx.Workspace)
	}

	db, err := database.Open(dbPath)
	if err != nil {
		return ctx, fmt.Errorf("conntecting to db: %w", err)
	}
	ctx.DB = db

	if err := InitDB(ctx); err != nil {
		db.Close()
		return ctx, fmt.Errorf("initializing database: %w", err)
	}
	if err := InitSystem(ctx); err != nil {
		db.Close()
		return ctx, fmt.Errorf("initializing system data: %w", err)
	}

	// Files from before the database are only in the default workspace.
	if ctx.InDefaultWorkspace() {
		if err := migrate.Legacy(ctx); err != nil {
			db.Close()
			return ctx, fmt.Errorf("running legacy migration: %w", err)
		}
	}
	if err := migrate.Run(ctx, migrate.LocalSequence, migrate.LocalMode); err != nil {
		db.Close()
		return ctx, fmt.Errorf("running migration: %w", err)
	}

	ret, err := setupCtx(ctx)
	if err != nil {
		db.Close()
		return ctx, fmt.Errorf("setting up the context: %w", err)
	}

	return ret, nil
}

// setupCtx enriches the base context with values from config file and database.
// This is called after files and database have been initialized. ctx.DB may
// be nil.
func setupCtx(ctx context.DnoteCtx) (context.DnoteCtx, error) {
	db := ctx.DB

	var sessionKey, workspaceUUID string
	var sessionKeyExpiry int64

	if db != nil {
		err := db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemSessionKey).Scan(&sessionKey)
		if err != nil && err != sql.ErrNoRows {
			return ctx, fmt.Errorf("finding sesison key: %w", err)
		}
		err = db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemSessionKeyExpiry).Scan(&sessionKeyExpiry)
		if err != nil && err != sql.ErrNoRows {
			return ctx, fmt.Errorf("finding sesison key expiry: %w", err)
		}
		err = db.QueryRow("SELECT value FROM system WHERE key = ?", consts.SystemWorkspaceUUID).Scan(&workspaceUUID)
		if err != nil && err != sql.ErrNoRows {
			return ctx, fmt.Errorf("finding workspace uuid: %w", err)
		}
	}

	// A session in the database wins over the shared login.
	sessionInDB := sessionKey != ""
	if !sessionInDB {
		c, ok, err := credentials.Read(ctx.Paths)
		if err != nil {
			return ctx, err
		}
		if ok {
			sessionKey = c.SessionKey
			sessionKeyExpiry = c.SessionKeyExpiry
		}
	}

	cf, err := config.Read(ctx)
	if err != nil {
		return ctx, fmt.Errorf("reading config: %w", err)
	}

	ret := context.DnoteCtx{
		Paths:              ctx.Paths,
		Version:            ctx.Version,
		Workspace:          ctx.Workspace,
		WorkspaceSource:    ctx.WorkspaceSource,
		WorkspaceUUID:      workspaceUUID,
		DB:                 ctx.DB,
		SessionKey:         sessionKey,
		SessionKeyExpiry:   sessionKeyExpiry,
		SessionInDB:        sessionInDB,
		APIEndpoint:        cf.APIEndpoint,
		Editor:             cf.Editor,
		Clock:              clock.New(),
		EnableUpgradeCheck: cf.EnableUpgradeCheck,
		HTTPClient:         client.NewRateLimitedHTTPClient(),
	}

	return ret, nil
}

// getLegacyDnotePath returns a legacy dnote directory path placed under
// the user's home directory
func getLegacyDnotePath(homeDir string) string {
	return fmt.Sprintf("%s/%s", homeDir, consts.LegacyDnoteDirName)
}

// InitDB initializes the database.
// Ideally this process must be a part of migration sequence. But it is performed
// seaprately because it is a prerequisite for legacy migration.
func InitDB(ctx context.DnoteCtx) error {
	log.Debug("initializing the database\n")

	db := ctx.DB

	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS notes
		(
			id integer PRIMARY KEY AUTOINCREMENT,
			uuid text NOT NULL,
			book_uuid text NOT NULL,
			content text NOT NULL,
			added_on integer NOT NULL,
			edited_on integer DEFAULT 0,
			public bool DEFAULT false
		)`)
	if err != nil {
		return fmt.Errorf("creating notes table: %w", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS books
		(
			uuid text PRIMARY KEY,
			label text NOT NULL
		)`)
	if err != nil {
		return fmt.Errorf("creating books table: %w", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS system
		(
			key string NOT NULL,
			value text NOT NULL
		)`)
	if err != nil {
		return fmt.Errorf("creating system table: %w", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS actions
		(
			uuid text PRIMARY KEY,
			schema integer NOT NULL,
			type text NOT NULL,
			data text NOT NULL,
			timestamp integer NOT NULL
		)`)
	if err != nil {
		return fmt.Errorf("creating actions table: %w", err)
	}

	_, err = db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_books_label ON books(label);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_notes_uuid ON notes(uuid);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_books_uuid ON books(uuid);
		CREATE INDEX IF NOT EXISTS idx_notes_book_uuid ON notes(book_uuid);`)
	if err != nil {
		return fmt.Errorf("creating indices: %w", err)
	}

	return nil
}

func initSystemKV(db *database.DB, key string, val string) error {
	var count int
	if err := db.QueryRow("SELECT count(*) FROM system WHERE key = ?", key).Scan(&count); err != nil {
		return fmt.Errorf("counting %s: %w", key, err)
	}

	if count > 0 {
		return nil
	}

	if _, err := db.Exec("INSERT INTO system (key, value) VALUES (?, ?)", key, val); err != nil {
		db.Rollback()
		return fmt.Errorf("inserting %s %s: %w", key, val, err)
	}

	return nil
}

// InitSystem inserts system data if missing
func InitSystem(ctx context.DnoteCtx) error {
	log.Debug("initializing the system\n")

	db := ctx.DB

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("beginning a transaction: %w", err)
	}

	nowStr := strconv.FormatInt(time.Now().Unix(), 10)
	if err := initSystemKV(tx, consts.SystemLastUpgrade, nowStr); err != nil {
		return fmt.Errorf("initializing system config for %s: %w", consts.SystemLastUpgrade, err)
	}
	if err := initSystemKV(tx, consts.SystemLastMaxUSN, "0"); err != nil {
		return fmt.Errorf("initializing system config for %s: %w", consts.SystemLastMaxUSN, err)
	}
	if err := initSystemKV(tx, consts.SystemLastSyncAt, "0"); err != nil {
		return fmt.Errorf("initializing system config for %s: %w", consts.SystemLastSyncAt, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}

	return nil
}

// getEditorCommand returns the system's editor command with appropriate flags,
// if necessary, to make the command wait until editor is close to exit.
func getEditorCommand() string {
	editor := os.Getenv("EDITOR")

	var ret string

	switch editor {
	case "atom":
		ret = "atom -w"
	case "subl":
		ret = "subl -n -w"
	case "code":
		ret = "code -n -w"
	case "mate":
		ret = "mate -w"
	case "vim":
		ret = "vim"
	case "nano":
		ret = "nano"
	case "emacs":
		ret = "emacs"
	case "nvim":
		ret = "nvim"
	default:
		ret = "vi"
	}

	return ret
}

// initConfigFile populates a new config file if it does not exist yet
func initConfigFile(ctx context.DnoteCtx, apiEndpoint string) error {
	path := config.GetPath(ctx)
	ok, err := utils.FileExists(path)
	if err != nil {
		return fmt.Errorf("checking if config exists: %w", err)
	}
	if ok {
		return nil
	}

	editor := getEditorCommand()

	// Use default API endpoint if none provided
	endpoint := apiEndpoint
	if endpoint == "" {
		endpoint = DefaultAPIEndpoint
	}

	cf := config.Config{
		Editor:             editor,
		APIEndpoint:        endpoint,
		EnableUpgradeCheck: false,
	}

	if err := config.Write(ctx, cf); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}

	return nil
}

// initFiles creates, if necessary, the dnote directory and files inside
func initFiles(ctx context.DnoteCtx, apiEndpoint string) error {
	if err := context.InitDnoteDirs(ctx.Paths); err != nil {
		return fmt.Errorf("creating the dnote dir: %w", err)
	}
	if err := initConfigFile(ctx, apiEndpoint); err != nil {
		return fmt.Errorf("generating the config file: %w", err)
	}

	return nil
}
