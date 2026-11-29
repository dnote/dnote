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

package app

import (
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/clock"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"github.com/pkg/errors"
	"gorm.io/gorm"
)

func setupStatsBook(t *testing.T, db *gorm.DB, userID int, label string, deleted bool) database.Book {
	b := database.Book{UUID: testutils.MustUUID(t), UserID: userID, Label: label, Deleted: deleted}
	testutils.MustExec(t, db.Save(&b), "preparing book")
	return b
}

func setupStatsNote(t *testing.T, db *gorm.DB, userID int, bookUUID, body string, addedOn time.Time, deleted bool) database.Note {
	n := database.Note{UUID: testutils.MustUUID(t), UserID: userID, BookUUID: bookUUID, Body: body, AddedOn: addedOn.UnixNano(), Deleted: deleted}
	testutils.MustExec(t, db.Save(&n), "preparing note")
	return n
}

func TestGetUserStats(t *testing.T) {
	db := testutils.InitMemoryDB(t)

	now := time.Date(2026, time.November, 28, 12, 0, 0, 0, time.UTC)
	c := clock.NewMock()
	c.SetNow(now)

	a := NewTest()
	a.DB = db
	a.Clock = c

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	anotherUser := testutils.SetupUserData(db, "bob@test.com", "pass1234")

	js := setupStatsBook(t, db, user.ID, "js", false)
	css := setupStatsBook(t, db, user.ID, "css", false)
	setupStatsBook(t, db, user.ID, "empty", false)
	setupStatsBook(t, db, user.ID, "gone", true)
	other := setupStatsBook(t, db, anotherUser.ID, "js", false)

	setupStatsNote(t, db, user.ID, js.UUID, "old js", now.Add(-60*24*time.Hour), false)
	setupStatsNote(t, db, user.ID, js.UUID, "new js", now.Add(-2*24*time.Hour), false)
	latest := setupStatsNote(t, db, user.ID, css.UUID, "new css", now.Add(-1*time.Hour), false)
	setupStatsNote(t, db, user.ID, js.UUID, "deleted", now.Add(-1*time.Minute), true)
	setupStatsNote(t, db, anotherUser.ID, other.UUID, "not mine", now, false)

	changedAt := time.Date(2026, time.November, 27, 9, 0, 0, 0, time.UTC)
	testutils.MustExec(t, db.Model(&database.Note{}).Where("user_id = ?", user.ID).UpdateColumn("updated_at", changedAt.Add(-time.Hour)), "preparing note updated_at")
	testutils.MustExec(t, db.Model(&database.Book{}).Where("user_id = ?", user.ID).UpdateColumn("updated_at", changedAt.Add(-2*time.Hour)), "preparing book updated_at")
	testutils.MustExec(t, db.Model(&latest).UpdateColumn("updated_at", changedAt), "preparing latest updated_at")
	testutils.MustExec(t, db.Model(&database.Note{}).Where("user_id = ?", anotherUser.ID).UpdateColumn("updated_at", now), "preparing other user's updated_at")

	stats, err := a.GetUserStats(user.ID, 2)
	if err != nil {
		t.Fatal(errors.Wrap(err, "getting stats"))
	}

	assert.Equal(t, stats.NoteCount, int64(3), "NoteCount mismatch")
	assert.Equal(t, stats.BookCount, int64(3), "BookCount mismatch")
	assert.Equal(t, stats.RecentAddCount, int64(2), "RecentAddCount mismatch")
	assert.Equal(t, stats.LastChangedAt.UTC(), changedAt, "LastChangedAt mismatch")

	assert.DeepEqual(t, stats.TopBooks, []BookStat{
		{Label: "js", NoteCount: 2},
		{Label: "css", NoteCount: 1},
	}, "TopBooks mismatch")

	assert.Equal(t, len(stats.RecentNotes), 2, "RecentNotes length mismatch")
	assert.Equal(t, stats.RecentNotes[0].Body, "new css", "RecentNotes[0] mismatch")
	assert.Equal(t, stats.RecentNotes[0].Book.Label, "css", "RecentNotes[0] book mismatch")
	assert.Equal(t, stats.RecentNotes[1].Body, "new js", "RecentNotes[1] mismatch")
}

func TestGetUserStatsEmpty(t *testing.T) {
	db := testutils.InitMemoryDB(t)

	a := NewTest()
	a.DB = db
	a.Clock = clock.NewMock()

	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

	stats, err := a.GetUserStats(user.ID, 5)
	if err != nil {
		t.Fatal(errors.Wrap(err, "getting stats"))
	}

	assert.Equal(t, stats.NoteCount, int64(0), "NoteCount mismatch")
	assert.Equal(t, stats.BookCount, int64(0), "BookCount mismatch")
	assert.Equal(t, stats.LastChangedAt == nil, true, "LastChangedAt should be nil")
	assert.Equal(t, len(stats.TopBooks), 0, "TopBooks should be empty")
	assert.Equal(t, len(stats.RecentNotes), 0, "RecentNotes should be empty")
}
