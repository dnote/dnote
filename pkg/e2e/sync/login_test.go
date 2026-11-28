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

package sync

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/consts"
	cliDatabase "github.com/dnote/dnote/pkg/cli/database"
	clitest "github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/pkg/errors"
)

// runLoginStdin runs dnote login with the given password piped to stdin
func runLoginStdin(t *testing.T, env testEnv, password string) (string, error) {
	cmd, stderr, stdout, err := clitest.NewDnoteCmd(env.CmdOpts, cliBinaryName,
		"login", "-u", "alice@example.com", "--password-stdin")
	if err != nil {
		t.Fatal(errors.Wrap(err, "getting command"))
	}
	cmd.Stdin = strings.NewReader(password)

	err = cmd.Run()
	return stdout.String() + stderr.String(), err
}

func countSessionKeys(t *testing.T, db *cliDatabase.DB) int {
	var count int
	cliDatabase.MustScan(t, "counting session keys",
		db.QueryRow("SELECT count(*) FROM system WHERE key = ?", consts.SystemSessionKey), &count)
	return count
}

func TestLogin_passwordStdin(t *testing.T) {
	t.Run("logs in and syncs", func(t *testing.T) {
		env := setupTestEnv(t)
		user := setupUser(t, env)

		output, err := runLoginStdin(t, env, "pass1234\n")
		if err != nil {
			t.Fatal(errors.Wrapf(err, "logging in. output:\n%s", output))
		}
		assert.Equal(t, countSessionKeys(t, env.DB), 1, "session key should be saved")

		clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "add", "js", "-c", "js1")
		clitest.RunDnoteCmd(t, env.CmdOpts, cliBinaryName, "sync")

		checkState(t, env.DB, user, env.ServerDB, systemState{
			clientNoteCount:  1,
			clientBookCount:  1,
			clientLastMaxUSN: 2,
			clientLastSyncAt: serverTime.Unix(),
			serverNoteCount:  1,
			serverBookCount:  1,
			serverUserMaxUSN: 2,
		})
	})

	t.Run("wrong password fails", func(t *testing.T) {
		env := setupTestEnv(t)
		setupUser(t, env)

		output, err := runLoginStdin(t, env, "wrongpass\n")
		assert.NotEqual(t, err, nil, "login with a wrong password should fail")
		assert.Equal(t, strings.Contains(output, "wrong login"), true,
			fmt.Sprintf("output should say wrong login. output:\n%s", output))
		assert.Equal(t, countSessionKeys(t, env.DB), 0, "no session key should be saved")
	})
}
