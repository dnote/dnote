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

package search

import (
	"fmt"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/listflags"
)

func setupPartialMatchDB(t *testing.T) *database.DB {
	db := database.InitTestMemoryDB(t)

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "b1-uuid", "b1")
	notes := []string{
		"buy a new notebook",
		"send the report (draft)",
		"東京の天気予報を確認する",
		"return the library book",
		"finish the homework",
	}
	for i, body := range notes {
		database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", fmt.Sprintf("n%d", i+1), "b1-uuid", body, 1)
	}

	return db
}

func resultUUIDs(results []Result) []string {
	uuids := []string{}
	for _, r := range results {
		uuids = append(uuids, r.UUID)
	}

	return uuids
}

func TestFindPartialMatch(t *testing.T) {
	testCases := []struct {
		phrase   string
		expected []string
	}{
		// whole word matches come before partial matches
		{"book", []string{"n4", "n1"}},
		{"Book", []string{"n4", "n1"}},
		{"work", []string{"n5"}},
		{"home", []string{"n5"}},
		{"draft", []string{"n2"}},
		{"(draft)", []string{"n2"}},
		{"天気予報", []string{"n3"}},
		{"book new", []string{"n1"}},
		// terms shorter than three characters match whole words only
		{"bo", []string{}},
		{"東京", []string{}},
		// a short term must still match when it is next to longer terms
		{"book zz", []string{}},
		{"book 東京", []string{}},
		{"book the", []string{"n4"}},
		{"nomatch", []string{}},
	}

	for _, tc := range testCases {
		t.Run(tc.phrase, func(t *testing.T) {
			db := setupPartialMatchDB(t)
			defer db.Close()

			results, err := Find(context.DnoteCtx{DB: db}, tc.phrase, "", listflags.Options{})
			assert.Equal(t, err, nil, "Find should succeed")
			assert.DeepEqual(t, resultUUIDs(results), tc.expected, "result mismatch")
		})
	}
}

func TestFindPartialMatchSnippet(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	results, err := Find(context.DnoteCtx{DB: db}, "work", "", listflags.Options{})
	assert.Equal(t, err, nil, "Find should succeed")
	assert.Equal(t, len(results), 1, "result count mismatch")
	assert.Equal(t, results[0].Snippet, "finish the home<dnotehl>work</dnotehl>", "snippet should highlight the matched part")
}

func TestFindPartialMatchBookFilter(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "b2-uuid", "b2")
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "n6", "b2-uuid", "a spare notebook", 1)

	results, err := Find(context.DnoteCtx{DB: db}, "book", "b2", listflags.Options{})
	assert.Equal(t, err, nil, "Find should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"n6"}, "result mismatch")
}

func TestFindAfterEditAndDelete(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}

	database.MustExec(t, "editing note", db, "UPDATE notes SET body = ? WHERE uuid = ?", "finish the essay", "n5")
	results, err := Find(ctx, "work", "", listflags.Options{})
	assert.Equal(t, err, nil, "Find should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{}, "edited note should no longer match")

	results, err = Find(ctx, "ssay", "", listflags.Options{})
	assert.Equal(t, err, nil, "Find should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"n5"}, "edited note should match its new body")

	database.MustExec(t, "deleting note", db, "DELETE FROM notes WHERE uuid = ?", "n1")
	results, err = Find(ctx, "book", "", listflags.Options{})
	assert.Equal(t, err, nil, "Find should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"n4"}, "deleted note should not match")
}

func TestFindOptions(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "b1-uuid", "b1")
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "n1", "b1-uuid", "disk", 100)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "n2", "b1-uuid", "disk disk disk", 300)
	database.MustExec(t, "inserting note 3", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, edited_on) VALUES (?, ?, ?, ?, ?)", "n3", "b1-uuid", "harddisk", 200, 400)

	testCases := []struct {
		name     string
		opts     listflags.Options
		expected []string
	}{
		{"relevance", listflags.Options{}, []string{"n2", "n1", "n3"}},
		{"newest", listflags.Options{Sort: listflags.SortNewest}, []string{"n2", "n3", "n1"}},
		{"oldest", listflags.Options{Sort: listflags.SortOldest}, []string{"n1", "n3", "n2"}},
		{"limit", listflags.Options{Limit: 2}, []string{"n2", "n1"}},
		{"since includes edited notes", listflags.Options{Since: 250}, []string{"n2", "n3"}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			results, err := Find(context.DnoteCtx{DB: db}, "disk", "", tc.opts)
			assert.Equal(t, err, nil, "Find should succeed")
			assert.DeepEqual(t, resultUUIDs(results), tc.expected, "result mismatch")
		})
	}
}
