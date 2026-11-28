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
	"strings"
	"sync"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/pkg/errors"
)

func getNoteBody(t *testing.T, db *database.DB, rowID int) string {
	var body string
	database.MustScan(t, "getting note body", db.QueryRow("SELECT body FROM notes WHERE rowid = ?", rowID), &body)
	return body
}

func TestEditAppend(t *testing.T) {
	t.Run("content flag", func(t *testing.T) {
		_, opts := setupTestEnv(t)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "edit", "2", "--append", "-c", "another line")

		assert.Equal(t, getNoteBody(t, db, 2), "Date object implements mathematical comparisons\nanother line", "body mismatch")

		var dirty bool
		database.MustScan(t, "getting dirty", db.QueryRow("SELECT dirty FROM notes WHERE rowid = ?", 2), &dirty)
		assert.Equal(t, dirty, true, "dirty mismatch")
	})

	t.Run("piped content", func(t *testing.T) {
		testDir, opts := setupTestEnv(t)
		useStuckEditor(t, testDir)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		_, _, err := runNonInteractive(t, opts, pipeWith(t, "from pipe\n"), "--dbPath", dbPath, "edit", "2", "--append")
		if err != nil {
			t.Fatal(errors.Wrap(err, "running edit"))
		}

		assert.Equal(t, getNoteBody(t, db, 2), "Date object implements mathematical comparisons\nfrom pipe", "body mismatch")
	})

	t.Run("with book flag", func(t *testing.T) {
		_, opts := setupTestEnv(t)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup5(t, db)

		testutils.RunDnoteCmd(t, opts, binaryName, "--dbPath", dbPath, "edit", "2", "-b", "linux", "--append", "-c", "moved")

		var body, bookUUID string
		database.MustScan(t, "getting note", db.QueryRow("SELECT body, book_uuid FROM notes WHERE rowid = ?", 2), &body, &bookUUID)
		assert.Equal(t, body, "n2 body\nmoved", "body mismatch")
		assert.Equal(t, bookUUID, "linux-book-uuid", "book mismatch")
	})

	t.Run("book is invalid", func(t *testing.T) {
		_, opts := setupTestEnv(t)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		cmd, stderr, _, err := testutils.NewDnoteCmd(opts, binaryName, "--dbPath", dbPath, "edit", "js", "--append", "-n", "javascript")
		if err != nil {
			t.Fatal(errors.Wrap(err, "creating command"))
		}
		if err := cmd.Run(); err == nil {
			t.Fatal("expected an error")
		}
		assert.Equal(t, strings.Contains(stderr.String(), "--append is invalid for editing a book"), true, "stderr mismatch: "+stderr.String())
	})

	t.Run("empty content flag is invalid", func(t *testing.T) {
		_, opts := setupTestEnv(t)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		cmd, stderr, _, err := testutils.NewDnoteCmd(opts, binaryName, "--dbPath", dbPath, "edit", "2", "--append", "-c", "")
		if err != nil {
			t.Fatal(errors.Wrap(err, "creating command"))
		}
		err = cmd.Run()
		if err == nil {
			t.Fatal("expected an error")
		}
		assert.Equal(t, cmd.ProcessState.ExitCode(), 2, "exit code mismatch")
		assert.Equal(t, strings.Contains(stderr.String(), "--content can't be empty with --append"), true, "stderr mismatch: "+stderr.String())
		assert.Equal(t, getNoteBody(t, db, 2), "Date object implements mathematical comparisons", "body should not change")
	})

	t.Run("concurrent appends", func(t *testing.T) {
		_, opts := setupTestEnv(t)
		db, dbPath := database.InitTestFileDB(t)
		testutils.Setup4(t, db)

		const n = 20
		var wg sync.WaitGroup
		errs := make([]string, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				cmd, stderr, _, err := testutils.NewDnoteCmd(opts, binaryName, "--dbPath", dbPath, "edit", "2", "--append", "-c", fmt.Sprintf("line %d", i))
				if err != nil {
					errs[i] = err.Error()
					return
				}
				if err := cmd.Run(); err != nil {
					errs[i] = fmt.Sprintf("%s: %s", err, stderr.String())
				}
			}(i)
		}
		wg.Wait()

		for i, e := range errs {
			if e != "" {
				t.Errorf("command %d failed: %s", i, e)
			}
		}

		lines := strings.Split(getNoteBody(t, db, 2), "\n")
		assert.Equal(t, len(lines), n+1, "line count mismatch")
		for i := 0; i < n; i++ {
			found := false
			for _, l := range lines {
				if l == fmt.Sprintf("line %d", i) {
					found = true
				}
			}
			assert.Equal(t, found, true, fmt.Sprintf("line %d missing", i))
		}
	})
}
