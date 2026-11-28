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
	"sync"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/testutils"
	"github.com/pkg/errors"
)

func TestConcurrentCommands(t *testing.T) {
	testDir, opts := setupTestEnv(t)
	testutils.RunDnoteCmd(t, opts, binaryName, "add", "js", "-c", "first")

	const n = 20
	var wg sync.WaitGroup
	errs := make([]string, 2*n)
	run := func(i int, arg ...string) {
		defer wg.Done()
		cmd, stderr, _, err := testutils.NewDnoteCmd(opts, binaryName, arg...)
		if err != nil {
			errs[i] = err.Error()
			return
		}
		if err := cmd.Run(); err != nil {
			errs[i] = fmt.Sprintf("%s: %s", err, stderr.String())
		}
	}

	for i := 0; i < n; i++ {
		wg.Add(2)
		go run(2*i, "add", "js", "-c", fmt.Sprintf("note %d", i))
		go run(2*i+1, "find", "note")
	}
	wg.Wait()

	for i, e := range errs {
		if e != "" {
			t.Errorf("command %d failed: %s", i, e)
		}
	}

	db := database.OpenTestDB(t, testDir)
	defer db.Close()
	var noteCount int
	if err := db.QueryRow("SELECT count(*) FROM notes").Scan(&noteCount); err != nil {
		t.Fatal(errors.Wrap(err, "counting notes"))
	}
	assert.Equal(t, noteCount, n+1, "note count mismatch")
}
