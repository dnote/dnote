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

package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/cobra"

	// commands
	"github.com/dnote/dnote/pkg/cli/cmd/add"
	"github.com/dnote/dnote/pkg/cli/cmd/config"
	"github.com/dnote/dnote/pkg/cli/cmd/edit"
	"github.com/dnote/dnote/pkg/cli/cmd/find"
	"github.com/dnote/dnote/pkg/cli/cmd/login"
	"github.com/dnote/dnote/pkg/cli/cmd/logout"
	"github.com/dnote/dnote/pkg/cli/cmd/remove"
	"github.com/dnote/dnote/pkg/cli/cmd/root"
	"github.com/dnote/dnote/pkg/cli/cmd/sync"
	"github.com/dnote/dnote/pkg/cli/cmd/version"
	"github.com/dnote/dnote/pkg/cli/cmd/view"
	"github.com/dnote/dnote/pkg/cli/cmd/workspace"
)

// apiEndpoint and versionTag are populated during link time
var apiEndpoint string
var versionTag = "master"

// parseFlag extracts the value of a global flag from command line arguments
// regardless of where it appears (before or after subcommand).
// Returns empty string if not found.
func parseFlag(args []string, name string) string {
	for i, arg := range args {
		if arg == "--" {
			break
		}
		// Handle --name=value
		if after, ok := strings.CutPrefix(arg, "--"+name+"="); ok {
			return after
		}
		// Handle --name value
		if arg == "--"+name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// parseDBPath extracts --dbPath flag value from command line arguments.
func parseDBPath(args []string) string {
	return parseFlag(args, "dbPath")
}

// commandName returns the name of the command in the arguments, or "" if
// there is none.
func commandName(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--dbPath" || arg == "--workspace" {
			i++
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

// commandsWithoutDB are the commands that work when the workspace doesn't
// exist, so that it can be added or chosen again.
var commandsWithoutDB = []string{"", "help", "version", "config", "workspace", "login", "logout"}

func main() {
	// Parse flags early to get --dbPath and --workspace before initializing
	// the database. We need to parse them manually because they can appear
	// after the subcommand (e.g., "dnote sync --full --dbPath=./custom.db")
	// and root.ParseFlags only parses flags before the subcommand.
	args := os.Args[1:]
	dbPath := parseDBPath(args)

	ws, err := infra.ChooseWorkspace(infra.NewPaths(), parseFlag(args, "workspace"), os.Getenv(context.WorkspaceEnv), dbPath)
	if err != nil {
		exitWithError(err)
	}

	// Initialize context - defaultAPIEndpoint is used when creating new config file
	ctx, err := infra.Init(infra.InitParams{
		Version:      versionTag,
		APIEndpoint:  apiEndpoint,
		DBPath:       dbPath,
		Workspace:    ws,
		AllowMissing: slices.Contains(commandsWithoutDB, commandName(args)),
	})
	if errors.As(err, new(infra.UnknownWorkspaceError)) {
		exitWithError(err)
	} else if err != nil {
		exitWithError(fmt.Errorf("initializing context: %w", err))
	}
	if ctx.DB != nil {
		defer ctx.DB.Close()
	}

	root.Register(remove.NewCmd(*ctx))
	root.Register(edit.NewCmd(*ctx))
	root.Register(login.NewCmd(*ctx))
	root.Register(logout.NewCmd(*ctx))
	root.Register(add.NewCmd(*ctx))
	root.Register(sync.NewCmd(*ctx))
	root.Register(version.NewCmd(*ctx))
	root.Register(view.NewCmd(*ctx))
	root.Register(find.NewCmd(*ctx))
	root.Register(config.NewCmd(*ctx))
	root.Register(workspace.NewCmd(*ctx))

	root.GetRoot().SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return infra.Usagef("%s", err.Error())
	})

	if err := root.Execute(); err != nil {
		if ctx.DB != nil {
			ctx.DB.Close()
		}
		exitWithError(classifyCobraError(err))
	}
}

// exitWithError prints the error, as JSON if --json was passed, and exits.
func exitWithError(err error) {
	if jsonRequested(os.Args[1:]) {
		output.JSON(os.Stderr, struct {
			Error string `json:"error"`
		}{err.Error()})
	} else {
		log.Errorf("%s\n", err.Error())
	}
	os.Exit(exitCode(err))
}

// Exit codes
const (
	exitError    = 1
	exitUsage    = 2
	exitNotFound = 3
)

// classifyCobraError turns cobra's unknown command error, which is a plain
// error, into a UsageError so that it exits with exitUsage.
func classifyCobraError(err error) error {
	if strings.HasPrefix(err.Error(), "unknown command ") {
		return infra.Usagef("%s", err.Error())
	}
	return err
}

func exitCode(err error) int {
	switch {
	case infra.IsUsageError(err):
		return exitUsage
	case database.IsNotFound(err):
		return exitNotFound
	default:
		return exitError
	}
}

// jsonRequested reports whether --json was passed, so that errors can be
// printed as JSON too.
func jsonRequested(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--json" || arg == "--json=true" {
			return true
		}
	}
	return false
}
