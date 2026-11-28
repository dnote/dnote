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

package view

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/listflags"
	"github.com/dnote/dnote/pkg/cli/output"
)

func TestGetNewlineIdx(t *testing.T) {
	testCases := []struct {
		input    string
		expected int
	}{
		{
			input:    "hello\nworld",
			expected: 5,
		},
		{
			input:    "hello\r\nworld",
			expected: 5,
		},
		{
			input:    "no newline here",
			expected: -1,
		},
		{
			input:    "",
			expected: -1,
		},
		{
			input:    "\n",
			expected: 0,
		},
		{
			input:    "\r\n",
			expected: 0,
		},
		{
			input:    "你好\n世界",
			expected: 2,
		},
		{
			input:    "你好\r\n世界",
			expected: 2,
		},
		{
			input:    "こんにちは\n世界",
			expected: 5,
		},
		{
			input:    "这是第一条工作总结了。\n这个工具看起来还是不错的。",
			expected: 11,
		},
		{
			input:    "这是第一条工作总结了。\r\n这个工具看起来还是不错的。",
			expected: 11,
		},
		{
			input:    "🚀\nnewline",
			expected: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("input: %q", tc.input), func(t *testing.T) {
			got := getNewlineIdx(tc.input)
			assert.Equal(t, got, tc.expected, "newline index mismatch")
		})
	}
}

func TestFormatBody(t *testing.T) {
	testCases := []struct {
		input           string
		expectedBody    string
		expectedExcerpt bool
	}{
		{
			input:           "single line",
			expectedBody:    "single line",
			expectedExcerpt: false,
		},
		{
			input:           "first line\nsecond line",
			expectedBody:    "first line",
			expectedExcerpt: true,
		},
		{
			input:           "first line\r\nsecond line",
			expectedBody:    "first line",
			expectedExcerpt: true,
		},
		{
			input:           "  spaced line  ",
			expectedBody:    "spaced line",
			expectedExcerpt: false,
		},
		{
			input:           "  first line  \nsecond line",
			expectedBody:    "first line",
			expectedExcerpt: true,
		},
		{
			input:           "",
			expectedBody:    "",
			expectedExcerpt: false,
		},
		{
			input:           "line with trailing newline\n",
			expectedBody:    "line with trailing newline",
			expectedExcerpt: false,
		},
		{
			input:           "line with trailing newlines\n\n",
			expectedBody:    "line with trailing newlines",
			expectedExcerpt: false,
		},
		{
			input:           "这是第一条工作总结了。\n这个工具看起来还是不错的。",
			expectedBody:    "这是第一条工作总结了。",
			expectedExcerpt: true,
		},
		{
			input:           "这是第一条工作总结了。\r\n这个工具看起来还是不错的。",
			expectedBody:    "这是第一条工作总结了。",
			expectedExcerpt: true,
		},
		{
			input:           "这是第一条工作总结了。",
			expectedBody:    "这是第一条工作总结了。",
			expectedExcerpt: false,
		},
		{
			input:           "这是第一条工作总结了。\n",
			expectedBody:    "这是第一条工作总结了。",
			expectedExcerpt: false,
		},
		{
			input:           "  这是第一条工作总结了。  \n第二行",
			expectedBody:    "这是第一条工作总结了。",
			expectedExcerpt: true,
		},
		{
			input:           "こんにちは世界\n二行目",
			expectedBody:    "こんにちは世界",
			expectedExcerpt: true,
		},
		{
			input:           "こんにちは世界\r\n二行目",
			expectedBody:    "こんにちは世界",
			expectedExcerpt: true,
		},
		{
			input:           "🚀 note with emoji 🎉\nsecond line",
			expectedBody:    "🚀 note with emoji 🎉",
			expectedExcerpt: true,
		},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("input: %q", tc.input), func(t *testing.T) {
			gotBody, gotExcerpt := formatBody(tc.input)
			assert.Equal(t, gotBody, tc.expectedBody, "formatted body mismatch")
			assert.Equal(t, gotExcerpt, tc.expectedExcerpt, "excerpt flag mismatch")
		})
	}
}

func TestListNotes(t *testing.T) {
	// Setup
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	bookUUID := "js-book-uuid"
	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bookUUID, "javascript")
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-1", bookUUID, "first note", 1515199943)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-2", bookUUID, "multiline note\nwith second line", 1515199945)

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	// Execute
	err := listNotes(ctx, &buf, "javascript", listflags.Options{})
	if err != nil {
		t.Fatal(err)
	}

	got := buf.String()

	// Verify output
	assert.Equal(t, strings.Contains(got, "on book javascript"), true, "should show book name")
	assert.Equal(t, strings.Contains(got, "first note"), true, "should contain first note")
	assert.Equal(t, strings.Contains(got, "multiline note"), true, "should show first line of multiline note")
	assert.Equal(t, strings.Contains(got, "[---More---]"), true, "should show more indicator for multiline note")
	assert.Equal(t, strings.Contains(got, "with second line"), false, "should not show second line of multiline note")
}

func TestListNotesMultibyte(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	bookUUID := "multibyte-book-uuid"
	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bookUUID, "working_summary")
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-1", bookUUID, "这是第一条工作总结了。\n这个工具看起来还是不错的。", 1515199943)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-2", bookUUID, "こんにちは世界\n二行目", 1515199944)
	database.MustExec(t, "inserting note 3", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-3", bookUUID, "Emoji test 🚀🌟\nline 2", 1515199945)

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	err := listNotes(ctx, &buf, "working_summary", listflags.Options{})
	assert.Equal(t, err, nil, "listNotes should succeed")

	got := buf.String()
	assert.Equal(t, strings.Contains(got, "on book working_summary"), true, "should show book name")
	assert.Equal(t, strings.Contains(got, "这是第一条工作总结了。"), true, "should contain full first line of Chinese note")
	assert.Equal(t, strings.Contains(got, "这个工具看起来还是不错的。"), false, "should not contain second line of Chinese note")
	assert.Equal(t, strings.Contains(got, "こんにちは世界"), true, "should contain full first line of Japanese note")
	assert.Equal(t, strings.Contains(got, "二行目"), false, "should not contain second line of Japanese note")
	assert.Equal(t, strings.Contains(got, "Emoji test 🚀🌟"), true, "should contain full first line of emoji note")
	assert.Equal(t, strings.Contains(got, "[---More---]"), true, "should show more indicator")
}

func TestListBooks(t *testing.T) {
	// Setup
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	b1UUID := "js-book-uuid"
	b2UUID := "linux-book-uuid"

	database.MustExec(t, "inserting book 1", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", b1UUID, "javascript")
	database.MustExec(t, "inserting book 2", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", b2UUID, "linux")

	// Add notes to test count
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-1", b1UUID, "note body 1", 1515199943)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-2", b1UUID, "note body 2", 1515199944)

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	// Execute
	err := listBooks(ctx, &buf, false)
	if err != nil {
		t.Fatal(err)
	}

	got := buf.String()

	// Verify output
	assert.Equal(t, strings.Contains(got, "javascript"), true, "should contain javascript book")
	assert.Equal(t, strings.Contains(got, "linux"), true, "should contain linux book")
	assert.Equal(t, strings.Contains(got, "(2)"), true, "should show 2 notes for javascript")
}

func TestListBooksJSON(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	database.MustExec(t, "inserting book 1", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "js-book-uuid", "javascript")
	database.MustExec(t, "inserting book 2", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "linux-book-uuid", "linux")
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-1", "js-book-uuid", "note body", 1515199943)

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	err := listBooksJSON(ctx, &buf, false)
	assert.Equal(t, err, nil, "listBooksJSON should succeed")

	var got []output.BookJSON
	assert.Equal(t, json.Unmarshal(buf.Bytes(), &got), nil, "output should be valid JSON")

	expected := []output.BookJSON{
		{UUID: "js-book-uuid", Label: "javascript", NoteCount: 1},
		{UUID: "linux-book-uuid", Label: "linux", NoteCount: 0},
	}
	assert.DeepEqual(t, got, expected, "books mismatch")
}

func TestListBooksJSONEmpty(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	err := listBooksJSON(ctx, &buf, false)
	assert.Equal(t, err, nil, "listBooksJSON should succeed")
	assert.Equal(t, strings.TrimSpace(buf.String()), "[]", "empty result should be an empty array")

	buf.Reset()
	err = listBooksJSON(ctx, &buf, true)
	assert.Equal(t, err, nil, "listBooksJSON with nameOnly should succeed")
	assert.Equal(t, strings.TrimSpace(buf.String()), "[]", "empty name-only result should be an empty array")
}

func TestListBooksJSONNameOnly(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	database.MustExec(t, "inserting book 1", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "js-book-uuid", "javascript")
	database.MustExec(t, "inserting book 2", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "linux-book-uuid", "linux")

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	err := listBooksJSON(ctx, &buf, true)
	assert.Equal(t, err, nil, "listBooksJSON should succeed")

	var got []string
	assert.Equal(t, json.Unmarshal(buf.Bytes(), &got), nil, "output should be valid JSON")
	assert.DeepEqual(t, got, []string{"javascript", "linux"}, "labels mismatch")
}

func TestListNotesJSON(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	addedOn := time.Date(2018, 1, 6, 0, 52, 23, 0, time.UTC).UnixNano()
	editedOn := time.Date(2018, 1, 7, 0, 0, 0, 0, time.UTC).UnixNano()

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "js-book-uuid", "javascript")
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-1", "js-book-uuid", "first note", addedOn)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, edited_on) VALUES (?, ?, ?, ?, ?)", "note-2", "js-book-uuid", "multiline note\nwith <html> & second line", addedOn+1, editedOn)

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	err := listNotesJSON(ctx, &buf, "javascript", listflags.Options{})
	assert.Equal(t, err, nil, "listNotesJSON should succeed")
	assert.Equal(t, strings.Contains(buf.String(), "<html> &"), true, "html characters should not be escaped")

	var got []output.NoteJSON
	assert.Equal(t, json.Unmarshal(buf.Bytes(), &got), nil, "output should be valid JSON")

	assert.Equal(t, len(got), 2, "should return two notes")
	assert.Equal(t, got[0].ID, 1, "note 1 id mismatch")
	assert.Equal(t, got[0].UUID, "note-1", "note 1 uuid mismatch")
	assert.Equal(t, got[0].Book, "javascript", "note 1 book mismatch")
	assert.Equal(t, got[0].Body, "first note", "note 1 body mismatch")
	assert.Equal(t, got[0].AddedOn.Equal(time.Unix(0, addedOn)), true, "note 1 added_on mismatch")
	assert.Equal(t, got[0].EditedOn == nil, true, "unedited note should have null edited_on")
	assert.Equal(t, got[1].Body, "multiline note\nwith <html> & second line", "note 2 should have the full body")
	assert.Equal(t, got[1].EditedOn != nil && got[1].EditedOn.Equal(time.Unix(0, editedOn)), true, "note 2 edited_on mismatch")
}

func TestListNotesJSONBookNotFound(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	ctx := context.DnoteCtx{DB: db}
	var buf bytes.Buffer

	err := listNotesJSON(ctx, &buf, "nonexistent", listflags.Options{})
	assert.NotEqual(t, err, nil, "should return error for non-existent book")
}

func TestListNotesOptions(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", "js-book-uuid", "javascript")
	database.MustExec(t, "inserting note 1", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-1", "js-book-uuid", "first", 100)
	database.MustExec(t, "inserting note 2", db, "INSERT INTO notes (uuid, book_uuid, body, added_on, edited_on) VALUES (?, ?, ?, ?, ?)", "note-2", "js-book-uuid", "second", 200, 500)
	database.MustExec(t, "inserting note 3", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-3", "js-book-uuid", "third", 300)
	database.MustExec(t, "inserting note 4", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "note-4", "js-book-uuid", "fourth", 400)

	testCases := []struct {
		name     string
		opts     listflags.Options
		expected []string
	}{
		{"default", listflags.Options{}, []string{"note-1", "note-2", "note-3", "note-4"}},
		{"newest", listflags.Options{Sort: listflags.SortNewest}, []string{"note-4", "note-3", "note-2", "note-1"}},
		{"limit", listflags.Options{Limit: 2}, []string{"note-1", "note-2"}},
		{"newest with limit", listflags.Options{Sort: listflags.SortNewest, Limit: 2}, []string{"note-4", "note-3"}},
		{"since includes edited notes", listflags.Options{Since: 300}, []string{"note-2", "note-3", "note-4"}},
		{"since after every note", listflags.Options{Since: 600}, []string{}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			infos, err := queryNotes(context.DnoteCtx{DB: db}, "javascript", tc.opts)
			assert.Equal(t, err, nil, "queryNotes should succeed")

			got := []string{}
			for _, info := range infos {
				got = append(got, info.UUID)
			}
			assert.DeepEqual(t, got, tc.expected, "notes mismatch")
		})
	}
}
