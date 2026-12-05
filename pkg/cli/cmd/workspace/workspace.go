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

// Package workspace implements the workspace command.
package workspace

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/dnote/dnote/pkg/cli/client"
	cliconfig "github.com/dnote/dnote/pkg/cli/config"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/cli/ui"
	"github.com/dnote/dnote/pkg/types"
	"github.com/spf13/cobra"
)

var example = `
  # List the workspaces
  dnote workspace list

  # Add a workspace, and add a note in it
  dnote workspace add work
  dnote add tasks -c "first task" --workspace work

  # Remove a workspace from this device and from the server
  dnote workspace remove work --yes --server`

var jsonFlag, yesFlag, serverFlag bool

// NewCmd returns a new workspace command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "workspace",
		Short:   "List, add, and remove workspaces",
		Long:    "List, add, and remove workspaces. Each workspace has its own books and notes, and syncs on its own. All workspaces share one login.",
		Example: example,
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List the workspaces on this device and on the server",
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return list(ctx, os.Stdout)
		},
	}
	listCmd.Flags().BoolVar(&jsonFlag, "json", false, "print the output as JSON")
	cmd.AddCommand(listCmd)

	cmd.AddCommand(&cobra.Command{
		Use:   "add <name>",
		Short: "Add a workspace on this device and on the server",
		Long:  "Add a workspace on this device and, when logged in, on the server. If the server already has a workspace with the name, this device syncs with it.",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return add(ctx, args[0])
		},
	})

	removeCmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a workspace and its notes from this device",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return remove(ctx, args[0])
		},
	}
	removeCmd.Flags().BoolVarP(&yesFlag, "yes", "y", false, "remove without asking for confirmation")
	removeCmd.Flags().BoolVar(&serverFlag, "server", false, "also remove the workspace and its notes from the server")
	cmd.AddCommand(removeCmd)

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

// workspaceJSON is a workspace in the output of workspace list --json.
type workspaceJSON struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	Local   bool   `json:"local"`
	// Server is nil when the server workspaces are unknown, such as when not
	// logged in.
	Server *bool `json:"server"`
}

// serverWorkspaces returns the workspaces on the server, and false if they
// can't be listed.
func serverWorkspaces(ctx context.DnoteCtx) ([]types.Workspace, bool) {
	if ctx.SessionKey == "" {
		return nil, false
	}

	ret, err := client.GetWorkspaces(ctx)
	if err != nil {
		if !client.IsForbidden(err) {
			log.Warnf("couldn't list the workspaces on the server: %s\n", err)
		}
		return nil, false
	}

	return ret, true
}

func list(ctx context.DnoteCtx, w io.Writer) error {
	localNames, err := infra.ListLocalWorkspaces(ctx.Paths)
	if err != nil {
		return err
	}
	remote, remoteOK := serverWorkspaces(ctx)

	onServer := map[string]bool{}
	for _, ws := range remote {
		onServer[ws.Name] = true
	}

	var ret []workspaceJSON
	seen := map[string]bool{}
	appendItem := func(name string, local bool) {
		item := workspaceJSON{Name: name, Current: name == ctx.Workspace, Local: local}
		if remoteOK {
			s := onServer[name]
			item.Server = &s
		}
		ret = append(ret, item)
		seen[name] = true
	}
	for _, name := range localNames {
		appendItem(name, true)
	}
	for _, ws := range remote {
		if !seen[ws.Name] {
			appendItem(ws.Name, false)
		}
	}

	if jsonFlag {
		return output.JSON(w, ret)
	}

	for _, ws := range ret {
		mark := " "
		if ws.Current {
			mark = "*"
		}

		note := ""
		if !ws.Local {
			note = " (only on the server)"
		} else if ws.Server != nil && !*ws.Server {
			note = " (not on the server)"
		}

		fmt.Fprintf(w, "%s %s%s\n", mark, ws.Name, note)
	}

	return nil
}

// linkedUUID returns the server workspace that a local workspace syncs with,
// or "" if it doesn't sync with one.
func linkedUUID(paths context.Paths, name string) (string, error) {
	db, err := database.Open(context.WorkspaceDBPath(paths, name))
	if err != nil {
		return "", err
	}
	defer db.Close()

	var ret string
	err = database.GetSystem(db, consts.SystemWorkspaceUUID, &ret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("reading the workspace uuid: %w", err)
	}

	return ret, nil
}

// findServerWorkspace returns the server workspace with the name, and false
// if there is none.
func findServerWorkspace(ctx context.DnoteCtx, name string) (types.Workspace, bool, error) {
	remote, err := client.GetWorkspaces(ctx)
	if client.IsForbidden(err) {
		return types.Workspace{}, false, errors.New("this token only works in one workspace, so it can't change workspaces")
	} else if client.IsNotFound(err) {
		return types.Workspace{}, false, errors.New("the server doesn't support workspaces. Upgrade the server first")
	} else if err != nil {
		return types.Workspace{}, false, err
	}

	for _, ws := range remote {
		if ws.Name == name {
			return ws, true, nil
		}
	}

	return types.Workspace{}, false, nil
}

func add(ctx context.DnoteCtx, name string) error {
	if err := infra.ValidateWorkspaceName(name); err != nil {
		return err
	}
	if name == context.DefaultWorkspace {
		return infra.Usagef("the default workspace always exists")
	}

	exists := infra.WorkspaceExists(ctx.Paths, name)
	if exists {
		uuid, err := linkedUUID(ctx.Paths, name)
		if err != nil {
			return err
		}
		if uuid != "" || ctx.SessionKey == "" {
			return fmt.Errorf("workspace %s already exists", name)
		}
	}

	var remote types.Workspace
	var onServer, created bool
	if ctx.SessionKey != "" {
		var err error
		remote, onServer, err = findServerWorkspace(ctx, name)
		if err != nil {
			return fmt.Errorf("finding the workspace on the server: %w", err)
		}
		if !onServer {
			remote, err = client.CreateWorkspace(ctx, name)
			if err != nil {
				return err
			}
			created = true
		}
	}

	wctx, err := infra.OpenWorkspace(ctx, name)
	if err != nil {
		return fmt.Errorf("creating the workspace: %w", err)
	}
	defer wctx.DB.Close()

	if remote.UUID != "" {
		if err := database.UpsertSystem(wctx.DB, consts.SystemWorkspaceUUID, remote.UUID); err != nil {
			return fmt.Errorf("saving the workspace uuid: %w", err)
		}
	}

	if err := infra.ShareLogin(ctx); err != nil {
		return fmt.Errorf("sharing the login with the workspace: %w", err)
	}

	switch {
	case exists:
		log.Successf("workspace %s now syncs with the server\n", name)
	case created:
		log.Successf("added workspace %s\n", name)
	case onServer:
		log.Successf("added workspace %s, which syncs with the one on the server\n", name)
	default:
		log.Successf("added workspace %s\n", name)
		log.Infof("not logged in, so it isn't on the server. To sync it, log in and run: dnote workspace add %s\n", name)
	}

	return nil
}

func remove(ctx context.DnoteCtx, name string) error {
	if err := infra.ValidateWorkspaceName(name); err != nil {
		return err
	}
	if name == context.DefaultWorkspace {
		return infra.Usagef("the default workspace can't be removed")
	}

	local := infra.WorkspaceExists(ctx.Paths, name)
	if !local && !serverFlag {
		return fmt.Errorf("workspace %s doesn't exist", name)
	}

	var uuid string
	if serverFlag {
		if ctx.SessionKey == "" {
			return errors.New("not logged in, so the workspace can't be removed from the server")
		}

		if local {
			var err error
			if uuid, err = linkedUUID(ctx.Paths, name); err != nil {
				return err
			}
		}
		if uuid == "" {
			ws, ok, err := findServerWorkspace(ctx, name)
			if err != nil {
				return fmt.Errorf("finding the workspace on the server: %w", err)
			}
			if !ok && !local {
				return fmt.Errorf("workspace %s doesn't exist", name)
			}
			uuid = ws.UUID
		}
	}

	if !yesFlag {
		where := "this device"
		if serverFlag {
			where = "this device and the server"
		}

		ok, err := ui.Confirm(fmt.Sprintf("remove workspace %s and all its notes from %s?", name, where), false)
		if errors.Is(err, ui.ErrNoAnswer) {
			return errors.New("no answer to the confirmation prompt; pass -y to remove without confirming")
		} else if err != nil {
			return err
		}
		if !ok {
			return errors.New("cancelled")
		}
	}

	if uuid != "" {
		err := client.DeleteWorkspace(ctx, uuid)
		if client.IsForbidden(err) {
			return errors.New("this token only works in one workspace, so it can't remove workspaces")
		} else if client.IsNotFound(err) {
			log.Warnf("workspace %s is already gone from the server\n", name)
		} else if err != nil {
			return err
		}
	}

	if local {
		if ctx.Workspace == name && ctx.DB != nil {
			ctx.DB.Close()
		}
		if err := os.RemoveAll(filepath.Dir(context.WorkspaceDBPath(ctx.Paths, name))); err != nil {
			return fmt.Errorf("removing the workspace files: %w", err)
		}
	}
	if err := os.Remove(context.WorkspaceConfigPath(ctx.Paths, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing the workspace settings: %w", err)
	}

	cf, err := cliconfig.ReadGlobal(ctx)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}
	if cf.Workspace == name {
		if err := cliconfig.SetValue(ctx, "workspace", context.DefaultWorkspace); err != nil {
			return fmt.Errorf("resetting the workspace setting: %w", err)
		}
		log.Infof("the workspace setting is now %s\n", context.DefaultWorkspace)
	}

	if serverFlag {
		log.Successf("removed workspace %s from this device and the server\n", name)
	} else {
		log.Successf("removed workspace %s from this device\n", name)
	}

	return nil
}
