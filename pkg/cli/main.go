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
	"os"
	"strings"

	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	_ "github.com/mattn/go-sqlite3"
	"github.com/pkg/errors"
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
)

// apiEndpoint and versionTag are populated during link time
var apiEndpoint string
var versionTag = "master"

// parseDBPath extracts --dbPath flag value from command line arguments
// regardless of where it appears (before or after subcommand).
// Returns empty string if not found.
func parseDBPath(args []string) string {
	for i, arg := range args {
		// Handle --dbPath=value
		if strings.HasPrefix(arg, "--dbPath=") {
			return strings.TrimPrefix(arg, "--dbPath=")
		}
		// Handle --dbPath value
		if arg == "--dbPath" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func main() {
	// Parse flags early to get --dbPath before initializing database
	// We need to manually parse --dbPath because it can appear after the subcommand
	// (e.g., "dnote sync --full --dbPath=./custom.db") and root.ParseFlags only
	// parses flags before the subcommand.
	dbPath := parseDBPath(os.Args[1:])

	// Initialize context - defaultAPIEndpoint is used when creating new config file
	ctx, err := infra.Init(versionTag, apiEndpoint, dbPath)
	if err != nil {
		panic(errors.Wrap(err, "initializing context"))
	}
	defer ctx.DB.Close()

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

	root.GetRoot().SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return infra.Usagef("%s", err.Error())
	})

	if err := root.Execute(); err != nil {
		err = classifyCobraError(err)
		if jsonRequested(os.Args[1:]) {
			output.JSON(os.Stderr, struct {
				Error string `json:"error"`
			}{err.Error()})
		} else {
			log.Errorf("%s\n", err.Error())
		}
		os.Exit(exitCode(err))
	}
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
