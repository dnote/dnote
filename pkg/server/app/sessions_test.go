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
	"errors"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
)

func TestCreateSession(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db
	user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

	session, err := a.CreateSession(user.ID, "test-agent", "203.0.113.7")
	assert.Equal(t, err, nil, "creating session")

	var got database.Session
	testutils.MustExec(t, db.Where("id = ?", session.ID).First(&got), "finding session")
	assert.Equal(t, got.UserAgent, "test-agent", "UserAgent mismatch")
	assert.Equal(t, got.IPAddress, "203.0.113.7", "IPAddress mismatch")
}

func TestListSessions(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db
	alice := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	bob := testutils.SetupUserData(db, "bob@test.com", "pass1234")

	now := time.Now()
	older := database.Session{UserID: alice.ID, Key: "older", LastUsedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}
	newer := database.Session{UserID: alice.ID, Key: "newer", LastUsedAt: now, ExpiresAt: now.Add(time.Hour)}
	expired := database.Session{UserID: alice.ID, Key: "expired", LastUsedAt: now, ExpiresAt: now.Add(-time.Hour)}
	other := database.Session{UserID: bob.ID, Key: "other", LastUsedAt: now, ExpiresAt: now.Add(time.Hour)}
	for _, s := range []*database.Session{&older, &newer, &expired, &other} {
		testutils.MustExec(t, db.Save(s), "preparing session")
	}

	got, err := a.ListSessions(alice.ID)
	assert.Equal(t, err, nil, "listing sessions")
	assert.Equal(t, len(got), 2, "session count mismatch")
	assert.Equal(t, got[0].Key, "newer", "first session mismatch")
	assert.Equal(t, got[1].Key, "older", "second session mismatch")
}

func TestDeleteUserSession(t *testing.T) {
	t.Run("own session", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db
		alice := testutils.SetupUserData(db, "alice@test.com", "pass1234")
		session := testutils.SetupSession(db, alice)

		deleted, err := a.DeleteUserSession(alice.ID, session.ID)
		assert.Equal(t, err, nil, "deleting session")
		assert.Equal(t, deleted.Key, session.Key, "deleted session mismatch")

		var count int64
		testutils.MustExec(t, db.Model(&database.Session{}).Count(&count), "counting sessions")
		assert.Equal(t, count, int64(0), "session should be deleted")
	})

	t.Run("other user's session", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db
		alice := testutils.SetupUserData(db, "alice@test.com", "pass1234")
		bob := testutils.SetupUserData(db, "bob@test.com", "pass1234")
		session := testutils.SetupSession(db, bob)

		_, err := a.DeleteUserSession(alice.ID, session.ID)
		assert.Equal(t, errors.Is(err, ErrNotFound), true, "should not find session")

		var count int64
		testutils.MustExec(t, db.Model(&database.Session{}).Count(&count), "counting sessions")
		assert.Equal(t, count, int64(1), "session should remain")
	})
}
