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

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
)

func setupConfigFile(t *testing.T, content string) (context.DnoteCtx, string) {
	dir := t.TempDir()
	ctx := context.DnoteCtx{Paths: context.Paths{Config: dir, LegacyDnote: filepath.Join(dir, "legacy")}}

	path := GetPath(ctx)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	return ctx, path
}

func readFile(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSetValue(t *testing.T) {
	t.Run("keeps comments, order, and unknown keys", func(t *testing.T) {
		ctx, path := setupConfigFile(t, `# my settings
editor: vim # my editor
apiEndpoint: http://localhost:3001/api
futureSetting:
  nested: [a, b]
enableUpgradeCheck: false
`)

		if err := SetValue(ctx, "apiEndpoint", "https://dnote.example.com/api"); err != nil {
			t.Fatal(err)
		}
		if err := SetValue(ctx, "editor", "nano"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, readFile(t, path), `# my settings
editor: nano # my editor
apiEndpoint: https://dnote.example.com/api
futureSetting:
  nested: [a, b]
enableUpgradeCheck: false
`, "config mismatch")
	})

	t.Run("adds a missing key", func(t *testing.T) {
		ctx, path := setupConfigFile(t, "editor: vim\n")

		if err := SetValue(ctx, "enableUpgradeCheck", true); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, readFile(t, path), "editor: vim\nenableUpgradeCheck: true\n", "config mismatch")
	})

	t.Run("empty file", func(t *testing.T) {
		ctx, path := setupConfigFile(t, "")

		if err := SetValue(ctx, "editor", "vim"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, readFile(t, path), "editor: vim\n", "config mismatch")
	})

	t.Run("keeps permissions", func(t *testing.T) {
		ctx, path := setupConfigFile(t, "editor: vim\n")

		if err := SetValue(ctx, "editor", "nano"); err != nil {
			t.Fatal(err)
		}

		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, info.Mode().Perm(), os.FileMode(0600), "permissions mismatch")
	})

	t.Run("leaves an invalid file unchanged", func(t *testing.T) {
		content := "- not\n- a mapping\n"
		ctx, path := setupConfigFile(t, content)

		if err := SetValue(ctx, "editor", "nano"); err == nil {
			t.Fatal("expected an error")
		}

		assert.Equal(t, readFile(t, path), content, "config should be unchanged")

		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, len(entries), 1, "temporary file should be removed")
	})
}
