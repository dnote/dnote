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

package cmd

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/log"
)

const tokenUsage = `Usage:
  dnote-server token [command]

Available commands:
  create: Create an API token for a user
  list: List a user's API tokens
  revoke: Revoke an API token`

// parseScopes parses a comma-separated list of scopes. "all" means every scope.
func parseScopes(s string) []string {
	if strings.TrimSpace(s) == "all" {
		return database.APITokenScopes
	}

	var ret []string
	for scope := range strings.SplitSeq(s, ",") {
		if scope = strings.TrimSpace(scope); scope != "" {
			ret = append(ret, scope)
		}
	}

	return ret
}

// findUserOrExit returns the user with the given email, or exits if there is none.
func findUserOrExit(a *app.App, email string) *database.User {
	user, err := a.GetUserByEmail(email)
	if err != nil {
		if errors.Is(err, app.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "Error: user with email %s not found\n", email)
		} else {
			log.ErrorWrap(err, "finding user")
		}
		os.Exit(1)
	}

	return user
}

func tokenCreateCmd(args []string, output io.Writer) {
	fs := setupFlagSet("create", "dnote-server token create")

	email := fs.String("email", "", "Email of the user who owns the token (required)")
	name := fs.String("name", "", "Token name (required)")
	scopes := fs.String("scopes", "", "Comma-separated scopes, or 'all' (required). Scopes: "+strings.Join(database.APITokenScopes, ", "))
	expiresInDays := fs.Int("expiresInDays", 0, "Days until the token expires (default: never)")
	workspace := fs.String("workspace", "", "Name of the only workspace the token works in (default: all)")
	dbPath := fs.String("dbPath", "", "Path to SQLite database file (env: DBPath, default: $XDG_DATA_HOME/dnote/server.db)")

	fs.Parse(args)

	requireString(fs, *email, "email")
	requireString(fs, *name, "name")
	requireString(fs, *scopes, "scopes")

	a, cleanup := createApp(fs, *dbPath)
	defer cleanup()

	user := findUserOrExit(a, *email)

	var workspaceUUID string
	if *workspace != "" {
		ws, err := a.GetWorkspaceByName(user.ID, *workspace)
		if errors.Is(err, app.ErrWorkspaceNotFound) {
			fmt.Fprintf(os.Stderr, "Error: workspace %s not found\n", *workspace)
			os.Exit(1)
		} else if err != nil {
			log.ErrorWrap(err, "finding workspace")
			os.Exit(1)
		}
		workspaceUUID = ws.UUID
	}

	_, value, err := a.CreateAPIToken(user.ID, *name, parseScopes(*scopes), *expiresInDays, workspaceUUID)
	if err != nil {
		var pErr interface{ Public() string }
		if errors.Is(err, app.ErrInvalidAPITokenScope) {
			fmt.Fprintf(os.Stderr, "Error: unknown scope in %q. Scopes: %s, or all\n", *scopes, strings.Join(database.APITokenScopes, ", "))
		} else if errors.As(err, &pErr) {
			fmt.Fprintf(os.Stderr, "Error: %s\n", pErr.Public())
		} else {
			log.ErrorWrap(err, "creating API token")
		}
		os.Exit(1)
	}

	fmt.Fprintln(os.Stderr, "Token created. Copy it now. It won't be shown again.")
	fmt.Fprintln(output, value)
}

func tokenListCmd(args []string, output io.Writer) {
	fs := setupFlagSet("list", "dnote-server token list")

	email := fs.String("email", "", "Email of the user who owns the tokens (required)")
	dbPath := fs.String("dbPath", "", "Path to SQLite database file (env: DBPath, default: $XDG_DATA_HOME/dnote/server.db)")

	fs.Parse(args)

	requireString(fs, *email, "email")

	a, cleanup := createApp(fs, *dbPath)
	defer cleanup()

	user := findUserOrExit(a, *email)

	tokens, err := a.ListAPITokens(user.ID)
	if err != nil {
		log.ErrorWrap(err, "listing API tokens")
		os.Exit(1)
	}

	const timeFormat = "2006-01-02T15:04:05Z"
	w := csv.NewWriter(output)
	for _, t := range tokens {
		lastUsed := ""
		if t.LastUsedAt != nil {
			lastUsed = t.LastUsedAt.UTC().Format(timeFormat)
		}

		expires := ""
		if t.ExpiresAt != nil {
			expires = t.ExpiresAt.UTC().Format(timeFormat)
		}

		w.Write([]string{strconv.Itoa(t.ID), t.Name, t.Scopes, t.Prefix, t.CreatedAt.UTC().Format(timeFormat), lastUsed, expires})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		log.ErrorWrap(err, "writing API tokens")
		os.Exit(1)
	}
}

func tokenRevokeCmd(args []string) {
	fs := setupFlagSet("revoke", "dnote-server token revoke")

	email := fs.String("email", "", "Email of the user who owns the token (required)")
	id := fs.Int("id", 0, "Token id, as shown by 'dnote-server token list' (required)")
	dbPath := fs.String("dbPath", "", "Path to SQLite database file (env: DBPath, default: $XDG_DATA_HOME/dnote/server.db)")

	fs.Parse(args)

	requireString(fs, *email, "email")
	if *id == 0 {
		requireString(fs, "", "id")
	}

	a, cleanup := createApp(fs, *dbPath)
	defer cleanup()

	user := findUserOrExit(a, *email)

	if err := a.DeleteAPIToken(user.ID, *id); err != nil {
		if errors.Is(err, app.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "Error: token %d not found for %s\n", *id, *email)
		} else {
			log.ErrorWrap(err, "revoking API token")
		}
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "Token %d revoked\n", *id)
}

func tokenCmd(args []string) {
	if len(args) < 1 {
		fmt.Println(tokenUsage)
		os.Exit(1)
	}

	subcommand := args[0]
	subArgs := args[1:]

	switch subcommand {
	case "create":
		tokenCreateCmd(subArgs, os.Stdout)
	case "list":
		tokenListCmd(subArgs, os.Stdout)
	case "revoke":
		tokenRevokeCmd(subArgs)
	default:
		fmt.Printf("Unknown subcommand: %s\n\n", subcommand)
		fmt.Println(tokenUsage)
		os.Exit(1)
	}
}
