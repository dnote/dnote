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

package cmd

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"gorm.io/gorm"
)

func withDB(t *testing.T, path string, fn func(db *gorm.DB)) {
	db := testutils.InitDB(path)
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()

	fn(db)
}

func TestParseScopes(t *testing.T) {
	assert.DeepEqual(t, parseScopes("read:note, add:note,,"), []string{"read:note", "add:note"}, "list mismatch")
	assert.DeepEqual(t, parseScopes("all"), database.APITokenScopes, "all mismatch")
}

func TestTokenCreateCmd(t *testing.T) {
	tmpDB := t.TempDir() + "/test.db"
	var user database.User
	withDB(t, tmpDB, func(db *gorm.DB) {
		user = testutils.SetupUserData(db, "alice@example.com", "password123")
	})

	var out bytes.Buffer
	tokenCreateCmd([]string{"--dbPath", tmpDB, "--email", "alice@example.com", "--name", "backup", "--scopes", "read:book,read:note", "--expiresInDays", "30"}, &out)

	value := strings.TrimSpace(out.String())
	assert.Equal(t, strings.HasPrefix(value, app.APITokenPrefix), true, "output should be the token")

	withDB(t, tmpDB, func(db *gorm.DB) {
		var token database.APIToken
		testutils.MustExec(t, db.First(&token), "finding token")
		assert.Equal(t, token.UserID, user.ID, "user mismatch")
		assert.Equal(t, token.Name, "backup", "name mismatch")
		assert.Equal(t, token.Scopes, "read:note read:book", "scopes mismatch")
		assert.Equal(t, token.Hash, app.HashAPIToken(value), "hash mismatch")
		if token.ExpiresAt == nil || !token.ExpiresAt.After(time.Now().AddDate(0, 0, 29)) {
			t.Fatal("token should expire in 30 days")
		}
	})
}

func TestTokenListCmd(t *testing.T) {
	tmpDB := t.TempDir() + "/test.db"
	withDB(t, tmpDB, func(db *gorm.DB) {
		alice := testutils.SetupUserData(db, "alice@example.com", "password123")
		bob := testutils.SetupUserData(db, "bob@example.com", "password123")
		a := app.NewTest()
		a.DB = db
		_, _, err := a.CreateAPIToken(alice.ID, "laptop, home", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "creating token")
		_, _, err = a.CreateAPIToken(bob.ID, "bob's", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "creating token")
	})

	var out bytes.Buffer
	tokenListCmd([]string{"--dbPath", tmpDB, "--email", "alice@example.com"}, &out)

	rows, err := csv.NewReader(&out).ReadAll()
	assert.Equal(t, err, nil, "parsing output")
	assert.Equal(t, len(rows), 1, "row count mismatch")
	assert.Equal(t, rows[0][1], "laptop, home", "name mismatch")
	assert.Equal(t, rows[0][2], "read:note", "scopes mismatch")
	assert.Equal(t, strings.HasPrefix(rows[0][3], app.APITokenPrefix), true, "prefix mismatch")
	assert.Equal(t, rows[0][5], "", "last used should be empty")
	assert.Equal(t, rows[0][6], "", "expiration should be empty")
}

func TestTokenRevokeCmd(t *testing.T) {
	tmpDB := t.TempDir() + "/test.db"
	var tokenID int
	withDB(t, tmpDB, func(db *gorm.DB) {
		alice := testutils.SetupUserData(db, "alice@example.com", "password123")
		a := app.NewTest()
		a.DB = db
		token, _, err := a.CreateAPIToken(alice.ID, "laptop", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "creating token")
		tokenID = token.ID
	})

	tokenRevokeCmd([]string{"--dbPath", tmpDB, "--email", "alice@example.com", "--id", strconv.Itoa(tokenID)})

	withDB(t, tmpDB, func(db *gorm.DB) {
		var count int64
		testutils.MustExec(t, db.Model(&database.APIToken{}).Count(&count), "counting tokens")
		assert.Equal(t, count, int64(0), "token should be revoked")
	})
}
