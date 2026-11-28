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
	"fmt"
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/listflags"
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

	results, err := findNotes(ctx, "disk usage", "", listflags.Options{})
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

	results, err := findNotes(ctx, "disk", "mac", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.Equal(t, len(results), 1, "should match one note in the mac book")
	assert.Equal(t, results[0].UUID, "note-2", "uuid mismatch")
}

func TestPrintResultsJSONEmpty(t *testing.T) {
	db := setupFindDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}

	results, err := findNotes(ctx, "nonexistentterm", "", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")

	var buf bytes.Buffer
	assert.Equal(t, printResultsJSON(&buf, results), nil, "printResultsJSON should succeed")
	assert.Equal(t, strings.TrimSpace(buf.String()), "[]", "empty result should be an empty array")
}

func setupPartialMatchDB(t *testing.T) *database.DB {
	db := database.InitTestMemoryDB(t)

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "b1-uuid", "b1")
	notes := []string{
		"buy a new notebook",
		"send the report (draft)",
		"東京の天気予報を確認する",
		"return the library book",
		"finish the homework",
		"visit tokyo (東京都) next week",
		"서울에서 만나요",
		"قرأت الكتاب فيها",
		"ฉันไปตลาด",
	}
	for i, body := range notes {
		database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", fmt.Sprintf("n%d", i+1), "b1-uuid", body, 1)
	}

	return db
}

func resultUUIDs(results []result) []string {
	uuids := []string{}
	for _, r := range results {
		uuids = append(uuids, r.UUID)
	}

	return uuids
}

func TestFindNotesPartialMatch(t *testing.T) {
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
		// except terms in substringScripts, which match inside words
		{"東京", []string{"n3", "n6"}},
		{"京", []string{"n3", "n6"}},
		{"天気 東京", []string{"n3"}},
		{"大阪", []string{}},
		{"서울", []string{"n7"}},
		{"天気予報 東京", []string{"n3"}},
		{"天気予報 大阪", []string{}},
		{"tokyo 東京", []string{"n6"}},
		{"ไป", []string{"n9"}},
		// short terms in other scripts still match whole words only
		{"في", []string{}},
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

			results, err := findNotes(context.DnoteCtx{DB: db}, tc.phrase, "", listflags.Options{})
			assert.Equal(t, err, nil, "findNotes should succeed")
			assert.DeepEqual(t, resultUUIDs(results), tc.expected, "result mismatch")
		})
	}
}

func TestFindNotesPartialMatchSnippet(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	results, err := findNotes(context.DnoteCtx{DB: db}, "work", "", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.Equal(t, len(results), 1, "result count mismatch")
	assert.Equal(t, results[0].Snippet, "finish the home<dnotehl>work</dnotehl>", "snippet should highlight the matched part")
}

func TestFindNotesPartialMatchBookFilter(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "b2-uuid", "b2")
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "x1", "b2-uuid", "a spare notebook", 1)

	results, err := findNotes(context.DnoteCtx{DB: db}, "book", "b2", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"x1"}, "result mismatch")
}

func TestFindNotesAfterEditAndDelete(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}

	database.MustExec(t, "editing note", db, "UPDATE notes SET body = ? WHERE uuid = ?", "finish the essay", "n5")
	results, err := findNotes(ctx, "work", "", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{}, "edited note should no longer match")

	results, err = findNotes(ctx, "ssay", "", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"n5"}, "edited note should match its new body")

	database.MustExec(t, "deleting note", db, "DELETE FROM notes WHERE uuid = ?", "n1")
	results, err = findNotes(ctx, "book", "", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"n4"}, "deleted note should not match")
}

func TestFindNotesOptions(t *testing.T) {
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
			results, err := findNotes(context.DnoteCtx{DB: db}, "disk", "", tc.opts)
			assert.Equal(t, err, nil, "findNotes should succeed")
			assert.DeepEqual(t, resultUUIDs(results), tc.expected, "result mismatch")
		})
	}
}

func TestFindNotesSubstringTermSnippet(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	results, err := findNotes(context.DnoteCtx{DB: db}, "天気 東京", "", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.Equal(t, len(results), 1, "result count mismatch")
	assert.Equal(t, results[0].Snippet, "<dnotehl>東京</dnotehl>の<dnotehl>天気</dnotehl>予報を確認する", "snippet should highlight every match")
}

func TestFindNotesSubstringTermFilters(t *testing.T) {
	db := setupPartialMatchDB(t)
	defer db.Close()

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "b2-uuid", "b2")
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "x1", "b2-uuid", "東京タワー", 100)

	ctx := context.DnoteCtx{DB: db}

	results, err := findNotes(ctx, "東京", "b2", listflags.Options{})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"x1"}, "book filter mismatch")

	results, err = findNotes(ctx, "東京", "", listflags.Options{Since: 50})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"x1"}, "since filter mismatch")

	results, err = findNotes(ctx, "東京", "", listflags.Options{Sort: listflags.SortNewest, Limit: 1})
	assert.Equal(t, err, nil, "findNotes should succeed")
	assert.DeepEqual(t, resultUUIDs(results), []string{"x1"}, "sort and limit mismatch")
}

func TestBuildSnippet(t *testing.T) {
	long := strings.Repeat("あ", 30) + "東京" + strings.Repeat("い", 30)

	testCases := []struct {
		body     string
		terms    []string
		expected string
	}{
		{"東京", []string{"東京"}, "<dnotehl>東京</dnotehl>"},
		{"東京と京都", []string{"京"}, "東<dnotehl>京</dnotehl>と<dnotehl>京</dnotehl>都"},
		{"東京都", []string{"東京", "京都"}, "<dnotehl>東京都</dnotehl>"},
		{"あああい", []string{"ああ"}, "<dnotehl>あああ</dnotehl>い"},
		{long, []string{"東京"}, "..." + strings.Repeat("あ", 10) + "<dnotehl>東京</dnotehl>" + strings.Repeat("い", 28) + "..."},
		{strings.Repeat("あ", 50), []string{"東京"}, strings.Repeat("あ", 40) + "..."},
	}

	for _, tc := range testCases {
		t.Run(tc.body, func(t *testing.T) {
			assert.Equal(t, buildSnippet(tc.body, tc.terms), tc.expected, "snippet mismatch")
		})
	}
}
