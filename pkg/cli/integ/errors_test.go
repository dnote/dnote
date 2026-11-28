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

package integ

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/pkg/errors"
)

// exitCodeOf returns the process exit code from the error of running a command.
func exitCodeOf(t *testing.T, err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatal(errors.Wrap(err, "running command"))
	}
	return exitErr.ExitCode()
}

func TestExitCodes(t *testing.T) {
	_, opts := setupTestEnv(t)
	if _, _, err := runNonInteractive(t, opts, devNull(t), "add", "js", "-c", "foo"); err != nil {
		t.Fatal(errors.Wrap(err, "adding a note"))
	}

	testCases := []struct {
		args     []string
		expected int
	}{
		{[]string{"view", "1"}, 0},
		// not found
		{[]string{"view", "999"}, 3},
		{[]string{"view", "nosuchbook"}, 3},
		{[]string{"edit", "999", "-c", "bar"}, 3},
		{[]string{"edit", "1", "-b", "nosuchbook"}, 3},
		{[]string{"remove", "999", "-y"}, 3},
		{[]string{"remove", "nosuchbook", "-y"}, 3},
		// usage
		{[]string{"nosuch"}, 2},
		{[]string{"nosuch", "--json"}, 2},
		{[]string{"add"}, 2},
		{[]string{"view", "--nosuchflag"}, 2},
		{[]string{"edit", "js", "-c", "bar"}, 2},
		{[]string{"view", "js", "--name-only"}, 2},
		{[]string{"view", "--limit", "1"}, 2},
		{[]string{"view", "1", "--sort", "newest"}, 2},
		{[]string{"view", "js", "--limit", "-1"}, 2},
		{[]string{"view", "js", "--sort", "relevance"}, 2},
		{[]string{"find", "foo", "--since", "7d"}, 2},
		// other errors
		{[]string{"add", "js"}, 1},
	}

	for _, tc := range testCases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, _, err := runNonInteractive(t, opts, devNull(t), tc.args...)
			assert.Equal(t, exitCodeOf(t, err), tc.expected, "exit code mismatch")
		})
	}
}

func TestJSONErrors(t *testing.T) {
	_, opts := setupTestEnv(t)

	testCases := []struct {
		args     []string
		wantJSON bool
	}{
		{[]string{"view", "999", "--json"}, true},
		{[]string{"view", "999", "--json=true"}, true},
		{[]string{"view", "999", "--json=false"}, false},
		{[]string{"view", "999"}, false},
		// after --, "--json" is an argument, not the flag
		{[]string{"add", "js", "--", "--json"}, false},
	}

	for _, tc := range testCases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, err := runNonInteractive(t, opts, devNull(t), tc.args...)
			assert.NotEqual(t, err, nil, "command should fail")
			assert.Equal(t, stdout, "", "stdout should be empty")

			if tc.wantJSON {
				var got map[string]string
				readJSON(t, stderr, &got)
				assert.Equal(t, got["error"], "note 999 not found", "error JSON mismatch")
			} else {
				assert.Equal(t, strings.HasPrefix(strings.TrimSpace(stderr), "⨯"), true, fmt.Sprintf("error should be plain text. stderr:\n%s", stderr))
			}
		})
	}
}

func TestHelpListsExitCodes(t *testing.T) {
	_, opts := setupTestEnv(t)

	stdout, _, err := runNonInteractive(t, opts, devNull(t), "--help")
	if err != nil {
		t.Fatal(errors.Wrap(err, "running help"))
	}
	assert.Equal(t, strings.Contains(stdout, "Exit codes:\n  0  success\n  1  error\n  2  unknown command, or invalid arguments or flags\n  3  note or book not found"), true,
		fmt.Sprintf("help should list exit codes. got:\n%s", stdout))
}
