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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/pkg/errors"
)

func TestConfig(t *testing.T) {
	t.Run("set and get apiEndpoint", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)

		testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "apiEndpoint", "http://192.168.1.5:3001/api/")
		got := testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "apiEndpoint")

		assert.Equal(t, got, "http://192.168.1.5:3001/api\n", "apiEndpoint mismatch")

		b, err := os.ReadFile(filepath.Join(testDir, "dnote", "dnoterc"))
		if err != nil {
			t.Fatal(errors.Wrap(err, "reading config"))
		}
		assert.Equal(t, strings.Contains(string(b), "apiEndpoint: http://192.168.1.5:3001/api\n"), true, "config file should have the new endpoint")
	})

	t.Run("set keeps comments and unknown keys", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)
		path := filepath.Join(testDir, "dnote", "dnoterc")

		testutils.RunDnoteCmd(t, opts, binaryName, "view")
		content := "# my settings\neditor: vim\napiEndpoint: http://localhost:3001/api\nfutureSetting: 1\n"
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(errors.Wrap(err, "writing config"))
		}

		testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "apiEndpoint", "https://dnote.example.com/api")

		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(errors.Wrap(err, "reading config"))
		}
		assert.Equal(t, string(b), "# my settings\neditor: vim\napiEndpoint: https://dnote.example.com/api\nfutureSetting: 1\n", "config mismatch")
	})

	t.Run("set keeps other settings", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "editor", "nano")
		testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "enableUpgradeCheck", "true")
		testutils.RunDnoteCmd(t, opts, binaryName, "config", "set", "apiEndpoint", "https://dnote.example.com/api")

		assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "editor"), "nano\n", "editor mismatch")
		assert.Equal(t, testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "enableUpgradeCheck"), "true\n", "enableUpgradeCheck mismatch")
	})

	t.Run("invalid input", func(t *testing.T) {
		_, opts := setupTestEnv(t)

		testCases := [][]string{
			{"config", "get"},
			{"config", "get", "nosuch"},
			{"config", "set", "nosuch", "value"},
			{"config", "set", "apiEndpoint"},
			{"config", "set", "apiEndpoint", "dnote.example.com/api"},
			{"config", "set", "apiEndpoint", "ftp://dnote.example.com/api"},
			{"config", "set", "enableUpgradeCheck", "maybe"},
			{"config", "set", "editor", " "},
		}

		for _, args := range testCases {
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				_, _, err := runNonInteractive(t, opts, devNull(t), args...)
				assert.Equal(t, exitCodeOf(t, err), 2, "exit code mismatch")
			})
		}

		got := testutils.RunDnoteCmd(t, opts, binaryName, "config", "get", "apiEndpoint")
		assert.NotEqual(t, got, "dnote.example.com/api\n", "invalid endpoint should not be saved")
	})
}
