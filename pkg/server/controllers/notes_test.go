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

package controllers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/presenters"
	"github.com/dnote/dnote/pkg/server/testutils"
)

func getExpectedNotePayload(n database.Note, b database.Book, u database.User) presenters.Note {
	return presenters.Note{
		UUID:      n.UUID,
		CreatedAt: truncateMicro(n.CreatedAt),
		UpdatedAt: truncateMicro(n.UpdatedAt),
		Body:      n.Body,
		AddedOn:   n.AddedOn,
		USN:       n.USN,
		Book: presenters.NoteBook{
			UUID:  b.UUID,
			Label: b.Label,
		},
		User: presenters.NoteUser{
			UUID: u.UUID,
		},
	}
}

func TestGetNotes(t *testing.T) {
	db := testutils.InitMemoryDB(t)

	// Setup
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	anotherUser := testutils.SetupUserData(db, "bob@test.com", "pass1234")

	b1 := database.Book{
		UUID:   testutils.MustUUID(t),
		UserID: user.ID,
		Label:  "js",
	}
	testutils.MustExec(t, db.Save(&b1), "preparing b1")
	b2 := database.Book{
		UUID:   testutils.MustUUID(t),
		UserID: user.ID,
		Label:  "css",
	}
	testutils.MustExec(t, db.Save(&b2), "preparing b2")
	b3 := database.Book{
		UUID:   testutils.MustUUID(t),
		UserID: anotherUser.ID,
		Label:  "css",
	}
	testutils.MustExec(t, db.Save(&b3), "preparing b3")

	n1 := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   user.ID,
		BookUUID: b1.UUID,
		Body:     "n1 content",
		USN:      11,
		Deleted:  false,
		AddedOn:  time.Date(2018, time.August, 10, 23, 0, 0, 0, time.UTC).UnixNano(),
	}
	testutils.MustExec(t, db.Save(&n1), "preparing n1")
	n2 := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   user.ID,
		BookUUID: b1.UUID,
		Body:     "n2 content",
		USN:      14,
		Deleted:  false,
		AddedOn:  time.Date(2018, time.August, 11, 22, 0, 0, 0, time.UTC).UnixNano(),
	}
	testutils.MustExec(t, db.Save(&n2), "preparing n2")
	n3 := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   user.ID,
		BookUUID: b1.UUID,
		Body:     "n3 content",
		USN:      17,
		Deleted:  false,
		AddedOn:  time.Date(2017, time.January, 10, 23, 0, 0, 0, time.UTC).UnixNano(),
	}
	testutils.MustExec(t, db.Save(&n3), "preparing n3")
	n4 := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   user.ID,
		BookUUID: b2.UUID,
		Body:     "n4 content",
		USN:      18,
		Deleted:  false,
		AddedOn:  time.Date(2018, time.September, 10, 23, 0, 0, 0, time.UTC).UnixNano(),
	}
	testutils.MustExec(t, db.Save(&n4), "preparing n4")
	n5 := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   anotherUser.ID,
		BookUUID: b3.UUID,
		Body:     "n5 content",
		USN:      19,
		Deleted:  false,
		AddedOn:  time.Date(2018, time.August, 10, 23, 0, 0, 0, time.UTC).UnixNano(),
	}
	testutils.MustExec(t, db.Save(&n5), "preparing n5")
	n6 := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   user.ID,
		BookUUID: b1.UUID,
		Body:     "",
		USN:      11,
		Deleted:  true,
		AddedOn:  time.Date(2018, time.August, 10, 23, 0, 0, 0, time.UTC).UnixNano(),
	}
	testutils.MustExec(t, db.Save(&n6), "preparing n6")

	// Execute
	endpoint := "/api/v3/notes"

	req := testutils.MakeReq(server.URL, "GET", fmt.Sprintf("%s?year=2018&month=8", endpoint), "")
	res := testutils.HTTPAuthDo(t, db, req, user)

	// Test
	assert.StatusCodeEquals(t, res, http.StatusOK, "")

	var payload GetNotesResponse
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatal(fmt.Errorf("decoding payload: %w", err))
	}

	var n2Record, n1Record database.Note
	testutils.MustExec(t, db.Where("uuid = ?", n2.UUID).First(&n2Record), "finding n2Record")
	testutils.MustExec(t, db.Where("uuid = ?", n1.UUID).First(&n1Record), "finding n1Record")

	expected := GetNotesResponse{
		Notes: []presenters.Note{
			getExpectedNotePayload(n2Record, b1, user),
			getExpectedNotePayload(n1Record, b1, user),
		},
		Total: 2,
	}

	assert.DeepEqual(t, payload, expected, "payload mismatch")
}

func TestGetNote(t *testing.T) {
	db := testutils.InitMemoryDB(t)

	// Setup
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "user@test.com", "pass1234")
	anotherUser := testutils.SetupUserData(db, "another@test.com", "pass1234")

	b1 := database.Book{
		UUID:   testutils.MustUUID(t),
		UserID: user.ID,
		Label:  "js",
	}
	testutils.MustExec(t, db.Save(&b1), "preparing b1")

	note := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   user.ID,
		BookUUID: b1.UUID,
		Body:     "note content",
	}
	testutils.MustExec(t, db.Save(&note), "preparing note")
	deletedNote := database.Note{
		UUID:     testutils.MustUUID(t),
		UserID:   user.ID,
		BookUUID: b1.UUID,
		Deleted:  true,
	}
	testutils.MustExec(t, db.Save(&deletedNote), "preparing deletedNote")

	getURL := func(noteUUID string) string {
		return fmt.Sprintf("/api/v3/notes/%s", noteUUID)
	}

	t.Run("owner accessing note", func(t *testing.T) {
		// Execute
		url := getURL(note.UUID)
		req := testutils.MakeReq(server.URL, "GET", url, "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		// Test
		assert.StatusCodeEquals(t, res, http.StatusOK, "")

		var payload presenters.Note
		if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
			t.Fatal(fmt.Errorf("decoding payload: %w", err))
		}

		var noteRecord database.Note
		testutils.MustExec(t, db.Where("uuid = ?", note.UUID).First(&noteRecord), "finding noteRecord")

		expected := getExpectedNotePayload(noteRecord, b1, user)
		assert.DeepEqual(t, payload, expected, "payload mismatch")
	})

	t.Run("non-owner accessing note", func(t *testing.T) {
		// Execute
		url := getURL(note.UUID)
		req := testutils.MakeReq(server.URL, "GET", url, "")
		res := testutils.HTTPAuthDo(t, db, req, anotherUser)

		// Test
		assert.StatusCodeEquals(t, res, http.StatusNotFound, "")

		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(fmt.Errorf("reading body: %w", err))
		}

		assert.DeepEqual(t, string(body), "not found\n", "payload mismatch")
	})

	t.Run("guest accessing note", func(t *testing.T) {
		// Execute
		url := getURL(note.UUID)
		req := testutils.MakeReq(server.URL, "GET", url, "")
		res := testutils.HTTPDo(t, req)

		// Test
		assert.StatusCodeEquals(t, res, http.StatusUnauthorized, "")

		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(fmt.Errorf("reading body: %w", err))
		}

		assert.DeepEqual(t, string(body), "unauthorized\n", "payload mismatch")
	})

	t.Run("nonexistent", func(t *testing.T) {
		// Execute
		url := getURL("somerandomstring")
		req := testutils.MakeReq(server.URL, "GET", url, "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		// Test
		assert.StatusCodeEquals(t, res, http.StatusNotFound, "")

		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(fmt.Errorf("reading body: %w", err))
		}

		assert.DeepEqual(t, string(body), "not found\n", "payload mismatch")
	})

	t.Run("deleted", func(t *testing.T) {
		// Execute
		url := getURL(deletedNote.UUID)
		req := testutils.MakeReq(server.URL, "GET", url, "")
		res := testutils.HTTPAuthDo(t, db, req, user)

		// Test
		assert.StatusCodeEquals(t, res, http.StatusNotFound, "")

		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(fmt.Errorf("reading body: %w", err))
		}

		assert.DeepEqual(t, string(body), "not found\n", "payload mismatch")
	})
}

func TestCreateNote(t *testing.T) {
	db := testutils.InitMemoryDB(t)

	// Setup
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	testutils.SetMaxUSN(t, db, user, 101)

	b1 := database.Book{
		UUID:   testutils.MustUUID(t),
		UserID: user.ID,
		Label:  "js",
		USN:    58,
	}
	testutils.MustExec(t, db.Save(&b1), "preparing b1")

	// Execute

	dat := fmt.Sprintf(`{"book_uuid": "%s", "content": "note content"}`, b1.UUID)
	req := testutils.MakeReq(server.URL, "POST", "/api/v3/notes", dat)
	res := testutils.HTTPAuthDo(t, db, req, user)

	// Test
	assert.StatusCodeEquals(t, res, http.StatusCreated, "")

	var noteRecord database.Note
	var bookRecord database.Book
	var userRecord database.Workspace
	var bookCount, noteCount int64
	testutils.MustExec(t, db.Model(&database.Book{}).Count(&bookCount), "counting books")
	testutils.MustExec(t, db.Model(&database.Note{}).Count(&noteCount), "counting notes")
	testutils.MustExec(t, db.First(&noteRecord), "finding note")
	testutils.MustExec(t, db.Where("id = ?", b1.ID).First(&bookRecord), "finding book")
	testutils.MustExec(t, db.Where("user_id = ? AND name = ?", user.ID, database.DefaultWorkspaceName).First(&userRecord), "finding user record")

	assert.Equalf(t, bookCount, int64(1), "book count mismatch")
	assert.Equalf(t, noteCount, int64(1), "note count mismatch")

	assert.Equal(t, bookRecord.Label, b1.Label, "book name mismatch")
	assert.Equal(t, bookRecord.UUID, b1.UUID, "book uuid mismatch")
	assert.Equal(t, bookRecord.UserID, b1.UserID, "book user_id mismatch")
	assert.Equal(t, bookRecord.USN, 58, "book usn mismatch")

	assert.NotEqual(t, noteRecord.UUID, "", "note uuid should have been generated")
	assert.Equal(t, noteRecord.BookUUID, b1.UUID, "note book_uuid mismatch")
	assert.Equal(t, noteRecord.Body, "note content", "note content mismatch")
	assert.Equal(t, noteRecord.USN, 102, "note usn mismatch")
}

func TestDeleteNote(t *testing.T) {
	b1UUID := "37868a8e-a844-4265-9a4f-0be598084733"

	testCases := []struct {
		content        string
		deleted        bool
		originalUSN    int
		expectedUSN    int
		expectedMaxUSN int
	}{
		{
			content:        "n1 content",
			deleted:        false,
			originalUSN:    12,
			expectedUSN:    982,
			expectedMaxUSN: 982,
		},
		{
			content:        "",
			deleted:        true,
			originalUSN:    12,
			expectedUSN:    982,
			expectedMaxUSN: 982,
		},
	}

	for idx, tc := range testCases {
		t.Run(fmt.Sprintf("test case %d", idx), func(t *testing.T) {
			db := testutils.InitMemoryDB(t)

			// Setup
			a := app.NewTest()
			a.DB = db
			a.Clock = clock.NewMock()
			server := MustNewServer(t, &a)
			defer server.Close()

			user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
			testutils.SetMaxUSN(t, db, user, 981)

			b1 := database.Book{
				UUID:   b1UUID,
				UserID: user.ID,
				Label:  "js",
			}
			testutils.MustExec(t, db.Save(&b1), "preparing b1")
			note := database.Note{
				UUID:     testutils.MustUUID(t),
				UserID:   user.ID,
				BookUUID: b1.UUID,
				Body:     tc.content,
				Deleted:  tc.deleted,
				USN:      tc.originalUSN,
			}
			testutils.MustExec(t, db.Save(&note), "preparing note")

			// Execute
			endpoint := fmt.Sprintf("/api/v3/notes/%s", note.UUID)
			req := testutils.MakeReq(server.URL, "DELETE", endpoint, "")
			res := testutils.HTTPAuthDo(t, db, req, user)

			// Test
			assert.StatusCodeEquals(t, res, http.StatusOK, "")

			var bookRecord database.Book
			var noteRecord database.Note
			var userRecord database.Workspace
			var bookCount, noteCount int64
			testutils.MustExec(t, db.Model(&database.Book{}).Count(&bookCount), "counting books")
			testutils.MustExec(t, db.Model(&database.Note{}).Count(&noteCount), "counting notes")
			testutils.MustExec(t, db.Where("uuid = ?", note.UUID).First(&noteRecord), "finding note")
			testutils.MustExec(t, db.Where("id = ?", b1.ID).First(&bookRecord), "finding book")
			testutils.MustExec(t, db.Where("user_id = ? AND name = ?", user.ID, database.DefaultWorkspaceName).First(&userRecord), "finding user record")

			assert.Equalf(t, bookCount, int64(1), "book count mismatch")
			assert.Equalf(t, noteCount, int64(1), "note count mismatch")

			assert.Equal(t, noteRecord.UUID, note.UUID, "note uuid mismatch for test case")
			assert.Equal(t, noteRecord.Body, "", "note content mismatch for test case")
			assert.Equal(t, noteRecord.Deleted, true, "note deleted mismatch for test case")
			assert.Equal(t, noteRecord.BookUUID, note.BookUUID, "note book_uuid mismatch for test case")
			assert.Equal(t, noteRecord.UserID, note.UserID, "note user_id mismatch for test case")
			assert.Equal(t, noteRecord.USN, tc.expectedUSN, "note usn mismatch for test case")

			assert.Equal(t, userRecord.MaxUSN, tc.expectedMaxUSN, "user max_usn mismatch for test case")
		})
	}
}

func TestUpdateNote(t *testing.T) {
	updatedBody := "some updated content"

	b1UUID := "37868a8e-a844-4265-9a4f-0be598084733"
	b2UUID := "8f3bd424-6aa5-4ed5-910d-e5b38ab09f8c"

	type payloadData struct {
		Content  *string `schema:"content" json:"content,omitempty"`
		BookUUID *string `schema:"book_uuid" json:"book_uuid,omitempty"`
	}

	testCases := []struct {
		payload              testutils.PayloadWrapper
		noteUUID             string
		noteBookUUID         string
		noteBody             string
		noteDeleted          bool
		expectedNoteBody     string
		expectedNoteBookName string
		expectedNoteBookUUID string
	}{
		{
			payload: testutils.PayloadWrapper{
				Data: payloadData{
					Content: &updatedBody,
				},
			},
			noteUUID:             "ab50aa32-b232-40d8-b10f-10a7f9134053",
			noteBookUUID:         b1UUID,
			noteBody:             "original content",
			noteDeleted:          false,
			expectedNoteBookUUID: b1UUID,
			expectedNoteBody:     "some updated content",
			expectedNoteBookName: "css",
		},
		{
			payload: testutils.PayloadWrapper{
				Data: payloadData{
					BookUUID: &b1UUID,
				},
			},
			noteUUID:             "ab50aa32-b232-40d8-b10f-10a7f9134053",
			noteBookUUID:         b1UUID,
			noteBody:             "original content",
			noteDeleted:          false,
			expectedNoteBookUUID: b1UUID,
			expectedNoteBody:     "original content",
			expectedNoteBookName: "css",
		},
		{
			payload: testutils.PayloadWrapper{
				Data: payloadData{
					BookUUID: &b2UUID,
				},
			},
			noteUUID:             "ab50aa32-b232-40d8-b10f-10a7f9134053",
			noteBookUUID:         b1UUID,
			noteBody:             "original content",
			noteDeleted:          false,
			expectedNoteBookUUID: b2UUID,
			expectedNoteBody:     "original content",
			expectedNoteBookName: "js",
		},
		{
			payload: testutils.PayloadWrapper{
				Data: payloadData{
					BookUUID: &b2UUID,
					Content:  &updatedBody,
				},
			},
			noteUUID:             "ab50aa32-b232-40d8-b10f-10a7f9134053",
			noteBookUUID:         b1UUID,
			noteBody:             "original content",
			noteDeleted:          false,
			expectedNoteBookUUID: b2UUID,
			expectedNoteBody:     "some updated content",
			expectedNoteBookName: "js",
		},
		{
			payload: testutils.PayloadWrapper{
				Data: payloadData{
					BookUUID: &b1UUID,
					Content:  &updatedBody,
				},
			},
			noteUUID:             "ab50aa32-b232-40d8-b10f-10a7f9134053",
			noteBookUUID:         b1UUID,
			noteBody:             "",
			noteDeleted:          true,
			expectedNoteBookUUID: b1UUID,
			expectedNoteBody:     updatedBody,
			expectedNoteBookName: "js",
		},
	}

	for idx, tc := range testCases {
		t.Run(fmt.Sprintf("test case %d", idx), func(t *testing.T) {
			db := testutils.InitMemoryDB(t)

			// Setup
			a := app.NewTest()
			a.DB = db
			a.Clock = clock.NewMock()
			server := MustNewServer(t, &a)
			defer server.Close()

			user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

			testutils.SetMaxUSN(t, db, user, 101)

			b1 := database.Book{
				UUID:   b1UUID,
				UserID: user.ID,
				Label:  "css",
			}
			testutils.MustExec(t, db.Save(&b1), "preparing b1")
			b2 := database.Book{
				UUID:   b2UUID,
				UserID: user.ID,
				Label:  "js",
			}
			testutils.MustExec(t, db.Save(&b2), "preparing b2")

			note := database.Note{
				UUID:     tc.noteUUID,
				UserID:   user.ID,
				BookUUID: tc.noteBookUUID,
				Body:     tc.noteBody,
				Deleted:  tc.noteDeleted,
			}
			testutils.MustExec(t, db.Save(&note), "preparing note")

			// Execute
			var req *http.Request

			endpoint := fmt.Sprintf("/api/v3/notes/%s", note.UUID)
			req = testutils.MakeReq(server.URL, "PATCH", endpoint, tc.payload.ToJSON(t))

			res := testutils.HTTPAuthDo(t, db, req, user)

			// Test
			assert.StatusCodeEquals(t, res, http.StatusOK, "status code mismatch for test case")

			var bookRecord database.Book
			var noteRecord database.Note
			var userRecord database.Workspace
			var noteCount, bookCount int64
			testutils.MustExec(t, db.Model(&database.Book{}).Count(&bookCount), "counting books")
			testutils.MustExec(t, db.Model(&database.Note{}).Count(&noteCount), "counting notes")
			testutils.MustExec(t, db.Where("uuid = ?", note.UUID).First(&noteRecord), "finding note")
			testutils.MustExec(t, db.Where("id = ?", b1.ID).First(&bookRecord), "finding book")
			testutils.MustExec(t, db.Where("user_id = ? AND name = ?", user.ID, database.DefaultWorkspaceName).First(&userRecord), "finding user record")

			assert.Equalf(t, bookCount, int64(2), "book count mismatch")
			assert.Equalf(t, noteCount, int64(1), "note count mismatch")

			assert.Equal(t, noteRecord.UUID, tc.noteUUID, "note uuid mismatch for test case")
			assert.Equal(t, noteRecord.Body, tc.expectedNoteBody, "note content mismatch for test case")
			assert.Equal(t, noteRecord.BookUUID, tc.expectedNoteBookUUID, "note book_uuid mismatch for test case")
			assert.Equal(t, noteRecord.USN, 102, "note usn mismatch for test case")

			assert.Equal(t, userRecord.MaxUSN, 102, "user max_usn mismatch for test case")
		})
	}
}

func TestGetNotesSearch(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	b := database.Book{UUID: "ead8790f-aff9-4bdf-8eec-f734ccd29202", UserID: user.ID, Label: "js"}
	testutils.MustExec(t, db.Save(&b), "preparing book")
	n := database.Note{UUID: "0ecaac96-8d72-4e04-8925-5a21b79a16da", UserID: user.ID, BookUUID: b.UUID, Body: "a café on the moon"}
	testutils.MustExec(t, db.Save(&n), "preparing note")

	testCases := []struct {
		q     string
		total int64
	}{
		{"moon", 1},
		{"moon café", 1},
		{"moon sun", 0},
		{`moon "x`, 0},
	}

	for _, tc := range testCases {
		t.Run(tc.q, func(t *testing.T) {
			req := testutils.MakeReq(server.URL, "GET", "/api/v3/notes?q="+url.QueryEscape(tc.q), "")
			res := testutils.HTTPAuthDo(t, db, req, user)
			assert.StatusCodeEquals(t, res, http.StatusOK, "")

			var got GetNotesResponse
			if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
				t.Fatal(fmt.Errorf("decoding: %w", err))
			}
			assert.Equal(t, got.Total, tc.total, "total")
		})
	}
}

func TestNoteNotFound(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := app.NewTest()
	a.DB = db
	a.Clock = clock.NewMock()
	server := MustNewServer(t, &a)
	defer server.Close()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	missing := "0ecaac96-8d72-4e04-8925-5a21b79a16da"

	req := testutils.MakeReq(server.URL, "POST", "/api/v3/notes", fmt.Sprintf(`{"book_uuid": %q, "content": "x"}`, missing))
	assert.StatusCodeEquals(t, testutils.HTTPAuthDo(t, db, req, user), http.StatusNotFound, "creating a note in a missing book")

	req = testutils.MakeReq(server.URL, "PATCH", "/api/v3/notes/"+missing, `{"content": "x"}`)
	assert.StatusCodeEquals(t, testutils.HTTPAuthDo(t, db, req, user), http.StatusNotFound, "updating a missing note")

	req = testutils.MakeReq(server.URL, "DELETE", "/api/v3/notes/"+missing, "")
	assert.StatusCodeEquals(t, testutils.HTTPAuthDo(t, db, req, user), http.StatusNotFound, "deleting a missing note")

	req = testutils.MakeReq(server.URL, "DELETE", "/api/v3/notes/not-a-uuid", "")
	assert.StatusCodeEquals(t, testutils.HTTPAuthDo(t, db, req, user), http.StatusBadRequest, "deleting with an invalid uuid")
}
