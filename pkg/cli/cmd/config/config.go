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

// Package config implements the config command.
package config

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	cliconfig "github.com/dnote/dnote/pkg/cli/config"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"

	"github.com/spf13/cobra"
)

var example = `
  # Connect to your own server
  dnote config set apiEndpoint https://your.server/api

  # Print a setting
  dnote config get editor

  # Use the work workspace when no --workspace or DNOTE_WORKSPACE is given
  dnote config set workspace work`

// keys lists the settings in the order they are shown.
var keys = []string{"editor", "apiEndpoint", "enableUpgradeCheck", "workspace"}

// NewCmd returns a new config command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "config",
		Short:   "Read and change settings",
		Long:    "Read and change settings. The settings are " + strings.Join(keys, ", ") + ". In a workspace other than default, settings are read from and saved to the workspace's own settings, except workspace, which is always global.",
		Example: example,
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "get <key>",
		Short: "Print a setting",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return get(ctx, os.Stdout, args[0])
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "set <key> <value>",
		Short: "Change a setting",
		Args:  exactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			value, err := set(ctx, args[0], args[1])
			if err != nil {
				return err
			}

			suffix := ctx.WorkspaceSuffix()
			if args[0] == "workspace" {
				suffix = ""
			}
			log.Successf("set %s to %s%s\n", args[0], value, suffix)
			return nil
		},
	})

	return cmd
}

func exactArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return infra.Usagef("%s takes %d argument(s), got %d", cmd.Name(), n, len(args))
		}
		return nil
	}
}

func unknownKey(key string) error {
	return infra.Usagef("unknown setting %q. The settings are %s", key, strings.Join(keys, ", "))
}

func get(ctx context.DnoteCtx, w io.Writer, key string) error {
	cf, err := cliconfig.Read(ctx)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}

	var value string
	switch key {
	case "workspace":
		value = fmt.Sprintf("%s (%s)", ctx.Workspace, ctx.WorkspaceSource)
	case "editor":
		value = cf.Editor
	case "apiEndpoint":
		value = cf.APIEndpoint
	case "enableUpgradeCheck":
		value = strconv.FormatBool(cf.EnableUpgradeCheck)
	default:
		return unknownKey(key)
	}

	fmt.Fprintln(w, value)
	return nil
}

// setWorkspace changes the workspace setting in the global config file.
func setWorkspace(ctx context.DnoteCtx, value string) (string, error) {
	switch ctx.WorkspaceSource {
	case context.WorkspaceFromFlag:
		return "", infra.Usagef("the workspace setting can't be changed with --workspace")
	case context.WorkspaceFromEnv:
		return "", infra.Usagef("the workspace setting can't be changed while %s is set", context.WorkspaceEnv)
	}
	if err := infra.ValidateWorkspaceName(value); err != nil {
		return "", err
	}
	if !infra.WorkspaceExists(ctx.Paths, value) {
		return "", infra.ErrUnknownWorkspace(value)
	}
	if err := infra.CheckWorkspaceToken(ctx, "changing the workspace setting"); err != nil {
		return "", err
	}

	if err := cliconfig.SetValue(ctx, "workspace", value); err != nil {
		return "", fmt.Errorf("writing config: %w", err)
	}

	return value, nil
}

// set changes a setting and returns the value that was saved.
func set(ctx context.DnoteCtx, key, value string) (string, error) {
	if key == "workspace" {
		return setWorkspace(ctx, value)
	}

	var saved any

	switch key {
	case "editor":
		if strings.TrimSpace(value) == "" {
			return "", infra.Usagef("editor can't be empty")
		}
		saved = value
	case "apiEndpoint":
		endpoint, err := parseAPIEndpoint(value)
		if err != nil {
			return "", err
		}
		saved = endpoint
	case "enableUpgradeCheck":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return "", infra.Usagef("enableUpgradeCheck must be true or false")
		}
		saved = b
	default:
		return "", unknownKey(key)
	}

	path := cliconfig.WorkspacePath(ctx)
	if path == "" {
		path = cliconfig.GetPath(ctx)
	}
	if err := cliconfig.SetValueAt(path, key, saved); err != nil {
		return "", fmt.Errorf("writing config: %w", err)
	}

	return fmt.Sprint(saved), nil
}

// parseAPIEndpoint checks that value is an http or https URL and removes a trailing slash.
func parseAPIEndpoint(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", infra.Usagef("apiEndpoint must be a URL like https://your.server/api")
	}

	return strings.TrimRight(value, "/"), nil
}
