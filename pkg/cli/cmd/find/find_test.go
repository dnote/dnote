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

package find

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
)

func TestEscapePhraseSeparatesEveryTerm(t *testing.T) {
	got, err := escapePhrase("a bc")
	if err != nil {
		t.Fatal(err)
	}
	if want := `"a" "bc"`; got != want {
		t.Fatalf("escapePhrase() = %q, want %q", got, want)
	}
}

func TestPlainSnippet(t *testing.T) {
	got := plainSnippet("check <dnotehl>disk</dnotehl> usage\nwith df")
	assert.Equal(t, got, "check disk usage with df", "snippet mismatch")
}

func setupFindDB(t *testing.T) *database.DB {
	db := database.InitTestMemoryDB(t)

	database.MustExec(t, "inserting book 1", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "linux-book-uuid", "linux")
	database.MustExec(t, "inserting book 2", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "mac-book-uuid", "mac")
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-1", "linux-book-uuid", "Check disk usage with df -h\nsecond line", 1515199943000000000)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-2", "mac-book-uuid", "disk utility", 1515199944000000000)
	database.MustExec(t, "inserting note 3", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-3", "linux-book-uuid", "unrelated", 1515199945000000000)

	return db
}

func TestPrintResultsJSON(t *testing.T) {
	db := setupFindDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}

	results, err := findNotes(ctx, "disk usage", "")
	assert.Equal(t, err, nil, "findNotes should succeed")

	var buf bytes.Buffer
	assert.Equal(t, printResultsJSON(&buf, results), nil, "printResultsJSON should succeed")

	var got []resultJSON
	assert.Equal(t, json.Unmarshal(buf.Bytes(), &got), nil, "output should be valid JSON")

	assert.Equal(t, len(got), 1, "should match one note")
	assert.Equal(t, got[0].ID, 1, "id mismatch")
	assert.Equal(t, got[0].UUID, "note-1", "uuid mismatch")
	assert.Equal(t, got[0].Book, "linux", "book mismatch")
	assert.Equal(t, got[0].Body, "Check disk usage with df -h\nsecond line", "should include the full body")
	assert.Equal(t, got[0].Snippet, "Check disk usage with df -h second line", "snippet should be plain text")
	assert.Equal(t, strings.Contains(buf.String(), "dnotehl"), false, "should not include highlight markers")
}

func TestPrintResultsJSONBookFilter(t *testing.T) {
	db := setupFindDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}

	results, err := findNotes(ctx, "disk", "mac")
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.Equal(t, len(results), 1, "should match one note in the mac book")
	assert.Equal(t, results[0].UUID, "note-2", "uuid mismatch")
}

func TestPrintResultsJSONEmpty(t *testing.T) {
	db := setupFindDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}

	results, err := findNotes(ctx, "nonexistentterm", "")
	assert.Equal(t, err, nil, "findNotes should succeed")

	var buf bytes.Buffer
	assert.Equal(t, printResultsJSON(&buf, results), nil, "printResultsJSON should succeed")
	assert.Equal(t, strings.TrimSpace(buf.String()), "[]", "empty result should be an empty array")
}
