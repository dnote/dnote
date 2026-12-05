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

// Package ui provides the user interface for the program
package ui

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/utils"
	"golang.org/x/term"
)

// GetTmpContentPath returns the path to the temporary file containing
// content being added or edited
func GetTmpContentPath(ctx context.DnoteCtx) (string, error) {
	for i := 0; ; i++ {
		filename := fmt.Sprintf("%s_%d.%s", consts.TmpContentFileBase, i, consts.TmpContentFileExt)
		candidate := fmt.Sprintf("%s/%s", ctx.Paths.Cache, filename)

		ok, err := utils.FileExists(candidate)
		if err != nil {
			return "", fmt.Errorf("checking if file exists at %s: %w", candidate, err)
		}
		if !ok {
			return candidate, nil
		}
	}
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

func newEditorCmd(ctx context.DnoteCtx, fpath string) (*exec.Cmd, error) {
	args := strings.Fields(ctx.Editor)
	args = append(args, fpath)

	return exec.Command(args[0], args[1:]...), nil
}

// GetEditorInput gets the user input by launching a text editor and waiting for
// it to exit
func GetEditorInput(ctx context.DnoteCtx, fpath string) (string, error) {
	ok, err := utils.FileExists(fpath)
	if err != nil {
		return "", fmt.Errorf("checking if the file exists at %s: %w", fpath, err)
	}
	if !ok {
		f, err := os.Create(fpath)
		if err != nil {
			return "", fmt.Errorf("creating a temporary content file: %w", err)
		}
		err = f.Close()
		if err != nil {
			return "", fmt.Errorf("closing the temporary content file: %w", err)
		}
	}

	cmd, err := newEditorCmd(ctx, fpath)
	if err != nil {
		return "", fmt.Errorf("creating an editor command: %w", err)
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Keep what was saved if dnote is terminated while the editor is open
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)

	// Ignore the error because stdin may not be a terminal
	termState, _ := term.GetState(int(os.Stdin.Fd()))
	stdoutIsTerminal := term.IsTerminal(int(os.Stdout.Fd()))
	if stdoutIsTerminal {
		// Save the cursor position
		fmt.Fprint(os.Stdout, "\x1b7")
	}

	err = cmd.Start()
	if err != nil {
		return "", fmt.Errorf("launching an editor: %w", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	select {
	case err := <-done:
		if err != nil {
			return "", fmt.Errorf("waiting for the editor: %w", err)
		}
	case sig := <-sigs:
		// Stop the editor so it does not outlive dnote
		cmd.Process.Signal(sig)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}

		// The editor may not have reset the terminal before exiting
		if termState != nil {
			term.Restore(int(os.Stdin.Fd()), termState)
		}
		if stdoutIsTerminal {
			// Move the cursor back and clear what the editor printed while exiting
			fmt.Fprint(os.Stdout, "\x1b8\x1b[J")
		}
	}

	b, err := os.ReadFile(fpath)
	if err != nil {
		return "", fmt.Errorf("reading the temporary content file: %w", err)
	}

	err = os.Remove(fpath)
	if err != nil {
		return "", fmt.Errorf("removing the temporary content file: %w", err)
	}

	raw := string(b)

	return raw, nil
}
