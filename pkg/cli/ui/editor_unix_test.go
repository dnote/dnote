//go:build linux || darwin || freebsd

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

package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/utils"
)

func TestGetEditorInputTerminated(t *testing.T) {
	for _, sig := range []string{"TERM", "HUP"} {
		t.Run(sig, func(t *testing.T) {
			ctx := context.InitTestCtx(t)

			// The editor saves the file, then dnote is terminated while the editor is still open
			script := filepath.Join(t.TempDir(), "editor.sh")
			body := "#!/bin/sh\nprintf 'saved content' > \"$1\"\nkill -" + sig + " $PPID\nexec sleep 10\n"
			if err := os.WriteFile(script, []byte(body), 0755); err != nil {
				t.Fatal(err)
			}
			ctx.Editor = script

			fpath, err := GetTmpContentPath(ctx)
			if err != nil {
				t.Fatal(err)
			}

			got, err := GetEditorInput(ctx, fpath)
			if err != nil {
				t.Fatal(err)
			}

			assert.Equal(t, got, "saved content", "content mismatch")

			ok, err := utils.FileExists(fpath)
			if err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, ok, false, "tmp file should be removed")
		})
	}
}
