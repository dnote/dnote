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
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
)

func TestCreateAPIToken(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db
		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

		token, value, err := a.CreateAPIToken(user.ID, "  my script  ", []string{database.ScopeReadBook, database.ScopeReadNote, database.ScopeReadBook}, 0, "")
		assert.Equal(t, err, nil, "error mismatch")

		assert.Equal(t, strings.HasPrefix(value, APITokenPrefix), true, "value prefix mismatch")
		assert.Equal(t, token.Name, "my script", "name mismatch")
		assert.Equal(t, token.Scopes, "read:note read:book", "scopes mismatch")
		assert.Equal(t, token.Prefix, value[:len(token.Prefix)], "display prefix mismatch")

		var saved database.APIToken
		testutils.MustExec(t, db.First(&saved), "finding token")
		assert.Equal(t, saved.Hash, HashAPIToken(value), "hash mismatch")
		assert.NotEqual(t, saved.Hash, value, "value should not be stored")
		assert.Equal(t, saved.UserID, user.ID, "user mismatch")
		assert.Equal(t, saved.ExpiresAt == nil, true, "token should not expire")
	})

	t.Run("expiration", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db
		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

		before := time.Now()
		token, _, err := a.CreateAPIToken(user.ID, "script", []string{database.ScopeReadNote}, 30, "")
		assert.Equal(t, err, nil, "error mismatch")

		if token.ExpiresAt == nil {
			t.Fatal("token should expire")
		}
		assert.Equal(t, token.ExpiresAt.Before(before.AddDate(0, 0, 30)), false, "expires too early")
		assert.Equal(t, token.ExpiresAt.After(time.Now().AddDate(0, 0, 30)), false, "expires too late")
		assert.Equal(t, token.Expired(), false, "token should not be expired")
	})

	for _, days := range []int{-1, APITokenMaxExpiryDays + 1} {
		t.Run(fmt.Sprintf("expiration of %d days", days), func(t *testing.T) {
			db := testutils.InitMemoryDB(t)
			a := NewTest()
			a.DB = db
			user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

			_, _, err := a.CreateAPIToken(user.ID, "script", []string{database.ScopeReadNote}, days, "")
			assert.Equal(t, err, ErrInvalidAPITokenExpiry, "error mismatch")
		})
	}

	t.Run("unique values", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db
		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

		_, v1, err := a.CreateAPIToken(user.ID, "a", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "error mismatch")
		_, v2, err := a.CreateAPIToken(user.ID, "b", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "error mismatch")
		assert.NotEqual(t, v1, v2, "values should differ")
	})

	testCases := []struct {
		name      string
		tokenName string
		scopes    []string
		wantErr   error
	}{
		{"empty name", "   ", []string{database.ScopeReadNote}, ErrAPITokenNameRequired},
		{"name too long", strings.Repeat("가", 101), []string{database.ScopeReadNote}, ErrAPITokenNameTooLong},
		{"name with a control character", "script\x1b[31m", []string{database.ScopeReadNote}, ErrInvalidAPITokenName},
		{"unknown scope", "script", []string{database.ScopeReadNote, "admin"}, ErrInvalidAPITokenScope},
		{"no scopes", "script", nil, ErrAPITokenScopeRequired},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			db := testutils.InitMemoryDB(t)
			a := NewTest()
			a.DB = db
			user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

			_, _, err := a.CreateAPIToken(user.ID, tc.tokenName, tc.scopes, 0, "")
			assert.Equal(t, err, tc.wantErr, "error mismatch")

			var count int64
			testutils.MustExec(t, db.Model(&database.APIToken{}).Count(&count), "counting tokens")
			assert.Equal(t, count, int64(0), "token count mismatch")
		})
	}

	t.Run("too many tokens", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db
		alice := testutils.SetupUserData(db, "alice@test.com", "pass1234")
		bob := testutils.SetupUserData(db, "bob@test.com", "pass1234")

		for range APITokenMaxCount {
			_, _, err := a.CreateAPIToken(alice.ID, "script", []string{database.ScopeReadNote}, 0, "")
			assert.Equal(t, err, nil, "error mismatch")
		}

		_, _, err := a.CreateAPIToken(alice.ID, "script", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, ErrAPITokenLimitReached, "error mismatch")
		_, _, err = a.CreateAPIToken(bob.ID, "script", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "another user should not be limited")
	})

	t.Run("name of 100 multibyte characters", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db
		user := testutils.SetupUserData(db, "alice@test.com", "pass1234")

		_, _, err := a.CreateAPIToken(user.ID, strings.Repeat("가", 100), database.APITokenScopes, 0, "")
		assert.Equal(t, err, nil, "error mismatch")
	})
}

func TestListAPITokens(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db
	alice := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	bob := testutils.SetupUserData(db, "bob@test.com", "pass1234")

	_, _, err := a.CreateAPIToken(alice.ID, "first", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "error mismatch")
	_, _, err = a.CreateAPIToken(alice.ID, "second", database.APITokenScopes, 0, "")
	assert.Equal(t, err, nil, "error mismatch")
	_, _, err = a.CreateAPIToken(bob.ID, "bob's", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "error mismatch")

	tokens, err := a.ListAPITokens(alice.ID)
	assert.Equal(t, err, nil, "error mismatch")
	assert.Equal(t, len(tokens), 2, "token count mismatch")
	assert.Equal(t, tokens[0].Name, "second", "order mismatch")
	assert.Equal(t, tokens[1].Name, "first", "order mismatch")
}

func TestDeleteAPIToken(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db
	alice := testutils.SetupUserData(db, "alice@test.com", "pass1234")
	bob := testutils.SetupUserData(db, "bob@test.com", "pass1234")

	token, _, err := a.CreateAPIToken(alice.ID, "script", []string{database.ScopeReadNote}, 0, "")
	assert.Equal(t, err, nil, "error mismatch")

	assert.Equal(t, a.DeleteAPIToken(bob.ID, token.ID), ErrNotFound, "other user's delete error mismatch")
	assert.Equal(t, a.DeleteAPIToken(alice.ID, token.ID+100), ErrNotFound, "missing token error mismatch")

	var count int64
	testutils.MustExec(t, db.Model(&database.APIToken{}).Count(&count), "counting tokens")
	assert.Equal(t, count, int64(1), "token should remain")

	assert.Equal(t, a.DeleteAPIToken(alice.ID, token.ID), nil, "delete error mismatch")
	testutils.MustExec(t, db.Model(&database.APIToken{}).Count(&count), "counting tokens")
	assert.Equal(t, count, int64(0), "token should be deleted")
}
