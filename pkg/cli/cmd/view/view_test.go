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

package view

import (
	"fmt"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
)

func TestParseArgs(t *testing.T) {
	db := database.InitTestMemoryDB(t)
	defer db.Close()

	bookUUID := "8f3c1e2a-5b6d-4c7e-9f0a-1b2c3d4e5f60"
	noteUUID := "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b"
	database.MustExec(t, "inserting book", db, "INSERT INTO books (uuid, label) VALUES (?, ?)", bookUUID, "golang")
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", "first-note-uuid", bookUUID, "n1", 1)
	database.MustExec(t, "inserting note", db, "INSERT INTO notes (uuid, book_uuid, body, added_on) VALUES (?, ?, ?, ?)", noteUUID, bookUUID, "n2", 2)

	ctx := context.DnoteCtx{DB: db}

	testCases := []struct {
		args     []string
		expected resource
	}{
		{[]string{"golang"}, newBookResource("golang")},
		{[]string{"12"}, newNoteResource(12)},
		{[]string{"golang", "12"}, newNoteResource(12)},
		{[]string{noteUUID}, newNoteResource(2)},
		{[]string{bookUUID}, newBookResource("golang")},
	}

	for _, tc := range testCases {
		got, err := parseArgs(ctx, tc.args)
		assert.Equal(t, err, nil, fmt.Sprintf("error for %v", tc.args))
		assert.Equal(t, got, tc.expected, fmt.Sprintf("resource for %v", tc.args))
	}

	_, err := parseArgs(ctx, []string{"golang", "abc"})
	assert.NotEqual(t, err, nil, "should fail for an invalid rowid")
}
