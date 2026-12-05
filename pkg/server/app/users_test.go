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

package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/testutils"
	"golang.org/x/crypto/bcrypt"
)

func TestValidatePassword(t *testing.T) {
	testCases := []struct {
		name     string
		password string
		wantErr  error
	}{
		{
			name:     "valid password",
			password: "password123",
			wantErr:  nil,
		},
		{
			name:     "valid password exactly 8 chars",
			password: "12345678",
			wantErr:  nil,
		},
		{
			name:     "password too short",
			password: "1234567",
			wantErr:  ErrPasswordTooShort,
		},
		{
			name:     "empty password",
			password: "",
			wantErr:  ErrPasswordTooShort,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePassword(tc.password)
			assert.Equal(t, err, tc.wantErr, "error mismatch")
		})
	}
}

func TestCreateUser_ProValue(t *testing.T) {
	db := testutils.InitMemoryDB(t)

	a := NewTest()
	a.DB = db
	if _, err := a.CreateUser("alice@example.com", "pass1234", "pass1234"); err != nil {
		t.Fatal(fmt.Errorf("executing: %w", err))
	}

	var userCount int64
	var userRecord database.User
	testutils.MustExec(t, db.Model(&database.User{}).Count(&userCount), "counting user")
	testutils.MustExec(t, db.First(&userRecord), "finding user")

	assert.Equal(t, userCount, int64(1), "book count mismatch")

}

func TestGetUserByEmail(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "password123")

		a := NewTest()
		a.DB = db

		foundUser, err := a.GetUserByEmail("alice@example.com")

		assert.Equal(t, err, nil, "should not error")
		assert.Equal(t, foundUser.Email.String, "alice@example.com", "email mismatch")
		assert.Equal(t, foundUser.ID, user.ID, "user ID mismatch")
	})

	t.Run("not found", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		a := NewTest()
		a.DB = db

		user, err := a.GetUserByEmail("nonexistent@example.com")

		assert.Equal(t, err, ErrNotFound, "should return ErrNotFound")
		assert.Equal(t, user, (*database.User)(nil), "user should be nil")
	})
}

func TestGetAllUsers(t *testing.T) {
	t.Run("success with multiple users", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user1 := testutils.SetupUserData(db, "alice@example.com", "password123")
		user2 := testutils.SetupUserData(db, "bob@example.com", "password123")
		user3 := testutils.SetupUserData(db, "charlie@example.com", "password123")

		a := NewTest()
		a.DB = db

		users, err := a.GetAllUsers()

		assert.Equal(t, err, nil, "should not error")
		assert.Equal(t, len(users), 3, "should return 3 users")

		// Verify all users are returned
		emails := make(map[string]bool)
		for _, user := range users {
			emails[user.Email.String] = true
		}
		assert.Equal(t, emails["alice@example.com"], true, "alice should be in results")
		assert.Equal(t, emails["bob@example.com"], true, "bob should be in results")
		assert.Equal(t, emails["charlie@example.com"], true, "charlie should be in results")

		// Verify user details match
		for _, user := range users {
			if user.Email.String == "alice@example.com" {
				assert.Equal(t, user.ID, user1.ID, "alice ID mismatch")
			} else if user.Email.String == "bob@example.com" {
				assert.Equal(t, user.ID, user2.ID, "bob ID mismatch")
			} else if user.Email.String == "charlie@example.com" {
				assert.Equal(t, user.ID, user3.ID, "charlie ID mismatch")
			}
		}
	})

	t.Run("empty database", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		a := NewTest()
		a.DB = db

		users, err := a.GetAllUsers()

		assert.Equal(t, err, nil, "should not error")
		assert.Equal(t, len(users), 0, "should return 0 users")
	})

	t.Run("single user", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "password123")

		a := NewTest()
		a.DB = db

		users, err := a.GetAllUsers()

		assert.Equal(t, err, nil, "should not error")
		assert.Equal(t, len(users), 1, "should return 1 user")
		assert.Equal(t, users[0].Email.String, "alice@example.com", "email mismatch")
		assert.Equal(t, users[0].ID, user.ID, "user ID mismatch")
	})
}

func TestCreateUser(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		a := NewTest()
		a.DB = db
		if _, err := a.CreateUser("alice@example.com", "pass1234", "pass1234"); err != nil {
			t.Fatal(fmt.Errorf("executing: %w", err))
		}

		var userCount int64
		testutils.MustExec(t, db.Model(&database.User{}).Count(&userCount), "counting user")
		assert.Equal(t, userCount, int64(1), "user count mismatch")

		var userRecord database.User
		testutils.MustExec(t, db.First(&userRecord), "finding user")

		assert.Equal(t, userRecord.Email.String, "alice@example.com", "user email mismatch")

		passwordErr := bcrypt.CompareHashAndPassword([]byte(userRecord.Password.String), []byte("pass1234"))
		assert.Equal(t, passwordErr, nil, "Password mismatch")
	})

	t.Run("duplicate email", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		testutils.SetupUserData(db, "alice@example.com", "somepassword")

		a := NewTest()
		a.DB = db
		_, err := a.CreateUser("alice@example.com", "newpassword", "newpassword")

		assert.Equal(t, err, ErrDuplicateEmail, "error mismatch")

		var userCount int64
		testutils.MustExec(t, db.Model(&database.User{}).Count(&userCount), "counting user")

		assert.Equal(t, userCount, int64(1), "user count mismatch")
	})
}

func TestUpdateUserPassword(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "oldpassword123")

		err := UpdateUserPassword(db, &user, "newpassword123")

		assert.Equal(t, err, nil, "should not error")

		// Verify password was updated in database
		var updatedUser database.User
		testutils.MustExec(t, db.Where("id = ?", user.ID).First(&updatedUser), "finding updated user")

		// Verify new password works
		passwordErr := bcrypt.CompareHashAndPassword([]byte(updatedUser.Password.String), []byte("newpassword123"))
		assert.Equal(t, passwordErr, nil, "New password should match")

		// Verify old password no longer works
		oldPasswordErr := bcrypt.CompareHashAndPassword([]byte(updatedUser.Password.String), []byte("oldpassword123"))
		assert.NotEqual(t, oldPasswordErr, nil, "Old password should not match")
	})

	t.Run("password too short", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "oldpassword123")

		err := UpdateUserPassword(db, &user, "short")

		assert.Equal(t, err, ErrPasswordTooShort, "should return ErrPasswordTooShort")

		// Verify password was NOT updated in database
		var unchangedUser database.User
		testutils.MustExec(t, db.Where("id = ?", user.ID).First(&unchangedUser), "finding unchanged user")

		// Verify old password still works
		passwordErr := bcrypt.CompareHashAndPassword([]byte(unchangedUser.Password.String), []byte("oldpassword123"))
		assert.Equal(t, passwordErr, nil, "Old password should still match")
	})

	t.Run("empty password", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "oldpassword123")

		err := UpdateUserPassword(db, &user, "")

		assert.Equal(t, err, ErrPasswordTooShort, "should return ErrPasswordTooShort")

		// Verify password was NOT updated in database
		var unchangedUser database.User
		testutils.MustExec(t, db.Where("id = ?", user.ID).First(&unchangedUser), "finding unchanged user")

		// Verify old password still works
		passwordErr := bcrypt.CompareHashAndPassword([]byte(unchangedUser.Password.String), []byte("oldpassword123"))
		assert.Equal(t, passwordErr, nil, "Old password should still match")
	})

	t.Run("transaction rollback", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "oldpassword123")

		// Start a transaction and rollback to verify UpdateUserPassword respects transactions
		tx := db.Begin()
		err := UpdateUserPassword(tx, &user, "newpassword123")
		assert.Equal(t, err, nil, "should not error")
		tx.Rollback()

		// Verify password was NOT updated after rollback
		var unchangedUser database.User
		testutils.MustExec(t, db.Where("id = ?", user.ID).First(&unchangedUser), "finding unchanged user")

		// Verify old password still works
		passwordErr := bcrypt.CompareHashAndPassword([]byte(unchangedUser.Password.String), []byte("oldpassword123"))
		assert.Equal(t, passwordErr, nil, "Old password should still match after rollback")
	})

	t.Run("transaction commit", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "oldpassword123")

		// Start a transaction and commit to verify UpdateUserPassword respects transactions
		tx := db.Begin()
		err := UpdateUserPassword(tx, &user, "newpassword123")
		assert.Equal(t, err, nil, "should not error")
		tx.Commit()

		// Verify password was updated after commit
		var updatedUser database.User
		testutils.MustExec(t, db.Where("id = ?", user.ID).First(&updatedUser), "finding updated user")

		// Verify new password works
		passwordErr := bcrypt.CompareHashAndPassword([]byte(updatedUser.Password.String), []byte("newpassword123"))
		assert.Equal(t, passwordErr, nil, "New password should match after commit")
	})
}

func TestRemoveUser(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		testutils.SetupUserData(db, "alice@example.com", "password123")

		a := NewTest()
		a.DB = db

		err := a.RemoveUser("alice@example.com")

		assert.Equal(t, err, nil, "should not error")

		// Verify user was deleted
		var userCount int64
		testutils.MustExec(t, db.Model(&database.User{}).Count(&userCount), "counting users")
		assert.Equal(t, userCount, int64(0), "user should be deleted")
	})

	t.Run("deletes sessions and API tokens", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		alice := testutils.SetupUserData(db, "alice@example.com", "password123")
		bob := testutils.SetupUserData(db, "bob@example.com", "password123")

		a := NewTest()
		a.DB = db

		testutils.SetupSession(db, alice)
		_, _, err := a.CreateAPIToken(alice.ID, "script", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "creating token")
		_, _, err = a.CreateAPIToken(bob.ID, "script", []string{database.ScopeReadNote}, 0, "")
		assert.Equal(t, err, nil, "creating token")

		err = a.RemoveUser("alice@example.com")
		assert.Equal(t, err, nil, "should not error")

		var sessionCount, aliceTokenCount, bobTokenCount int64
		testutils.MustExec(t, db.Model(&database.Session{}).Where("user_id = ?", alice.ID).Count(&sessionCount), "counting sessions")
		testutils.MustExec(t, db.Model(&database.APIToken{}).Where("user_id = ?", alice.ID).Count(&aliceTokenCount), "counting tokens")
		testutils.MustExec(t, db.Model(&database.APIToken{}).Where("user_id = ?", bob.ID).Count(&bobTokenCount), "counting tokens")
		assert.Equal(t, sessionCount, int64(0), "sessions should be deleted")
		assert.Equal(t, aliceTokenCount, int64(0), "tokens should be deleted")
		assert.Equal(t, bobTokenCount, int64(1), "other user's tokens should remain")
	})

	t.Run("user not found", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		a := NewTest()
		a.DB = db

		err := a.RemoveUser("nonexistent@example.com")

		assert.Equal(t, err, ErrNotFound, "should return ErrNotFound")
	})

	t.Run("user has notes", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "password123")

		book := database.Book{UserID: user.ID, Label: "testbook", Deleted: false}
		testutils.MustExec(t, db.Save(&book), "creating book")

		note := database.Note{UserID: user.ID, BookUUID: book.UUID, Body: "test note", Deleted: false}
		testutils.MustExec(t, db.Save(&note), "creating note")

		a := NewTest()
		a.DB = db

		err := a.RemoveUser("alice@example.com")

		assert.Equal(t, err, ErrUserHasExistingResources, "should return ErrUserHasExistingResources")

		// Verify user was NOT deleted
		var userCount int64
		testutils.MustExec(t, db.Model(&database.User{}).Count(&userCount), "counting users")
		assert.Equal(t, userCount, int64(1), "user should not be deleted")

	})

	t.Run("user has books", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "password123")

		book := database.Book{UserID: user.ID, Label: "testbook", Deleted: false}
		testutils.MustExec(t, db.Save(&book), "creating book")

		a := NewTest()
		a.DB = db

		err := a.RemoveUser("alice@example.com")

		assert.Equal(t, err, ErrUserHasExistingResources, "should return ErrUserHasExistingResources")

		// Verify user was NOT deleted
		var userCount int64
		testutils.MustExec(t, db.Model(&database.User{}).Count(&userCount), "counting users")
		assert.Equal(t, userCount, int64(1), "user should not be deleted")

	})

	t.Run("user has deleted notes and books", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)

		user := testutils.SetupUserData(db, "alice@example.com", "password123")

		book := database.Book{UserID: user.ID, Label: "testbook", Deleted: false}
		testutils.MustExec(t, db.Save(&book), "creating book")

		note := database.Note{UserID: user.ID, BookUUID: book.UUID, Body: "test note", Deleted: false}
		testutils.MustExec(t, db.Save(&note), "creating note")

		// Soft delete the note and book
		testutils.MustExec(t, db.Model(&note).Update("deleted", true), "soft deleting note")
		testutils.MustExec(t, db.Model(&book).Update("deleted", true), "soft deleting book")

		a := NewTest()
		a.DB = db

		err := a.RemoveUser("alice@example.com")

		assert.Equal(t, err, nil, "should not error when user only has deleted notes and books")

		// Verify user was deleted
		var userCount int64
		testutils.MustExec(t, db.Model(&database.User{}).Count(&userCount), "counting users")
		assert.Equal(t, userCount, int64(0), "user should be deleted")

	})
}

func TestHasUsers(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db

	got, err := a.HasUsers()
	if err != nil {
		t.Fatal(fmt.Errorf("checking users: %w", err))
	}
	assert.Equal(t, got, false, "should have no users")

	testutils.SetupUserData(db, "alice@example.com", "pass1234")

	got, err = a.HasUsers()
	if err != nil {
		t.Fatal(fmt.Errorf("checking users: %w", err))
	}
	assert.Equal(t, got, true, "should have users")
}

func TestResetPassword(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db

		user := testutils.SetupUserData(db, "user@test.com", "oldpassword")
		if _, err := a.SignIn(&user, "", ""); err != nil {
			t.Fatal(fmt.Errorf("signing in: %w", err))
		}
		resetToken := database.Token{UserID: user.ID, Value: "abc", Type: database.TokenTypeResetPassword}
		testutils.MustExec(t, db.Save(&resetToken), "preparing token")

		if _, err := a.ResetPassword("abc", "newpassword"); err != nil {
			t.Fatal(fmt.Errorf("resetting password: %w", err))
		}

		var userRecord database.User
		testutils.MustExec(t, db.Where("id = ?", user.ID).First(&userRecord), "finding user")
		assert.Equal(t, bcrypt.CompareHashAndPassword([]byte(userRecord.Password.String), []byte("newpassword")), nil, "password mismatch")

		var tokenRecord database.Token
		testutils.MustExec(t, db.Where("id = ?", resetToken.ID).First(&tokenRecord), "finding token")
		assert.NotEqual(t, tokenRecord.UsedAt, (*time.Time)(nil), "token should be used")

		var sessionCount int64
		testutils.MustExec(t, db.Model(&database.Session{}).Count(&sessionCount), "counting sessions")
		assert.Equal(t, sessionCount, int64(0), "session count mismatch")

		_, err := a.ResetPassword("abc", "anotherpassword")
		assert.Equal(t, err, error(ErrInvalidToken), "reusing token error mismatch")
	})

	t.Run("expired token", func(t *testing.T) {
		db := testutils.InitMemoryDB(t)
		a := NewTest()
		a.DB = db

		user := testutils.SetupUserData(db, "user@test.com", "oldpassword")
		resetToken := database.Token{UserID: user.ID, Value: "abc", Type: database.TokenTypeResetPassword}
		testutils.MustExec(t, db.Save(&resetToken), "preparing token")
		testutils.MustExec(t, db.Model(&resetToken).Update("created_at", time.Now().Add(-11*time.Minute)), "expiring token")

		_, err := a.ResetPassword("abc", "newpassword")
		assert.Equal(t, err, error(ErrPasswordResetTokenExpired), "error mismatch")
	})
}

func TestRequestPasswordReset_NotFound(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db

	if err := a.RequestPasswordReset("nobody@test.com"); err != nil {
		t.Fatal(fmt.Errorf("requesting password reset: %w", err))
	}

	var tokenCount int64
	testutils.MustExec(t, db.Model(&database.Token{}).Count(&tokenCount), "counting tokens")
	assert.Equal(t, tokenCount, int64(0), "token count mismatch")
}

func TestResetPassword_ExpiresOtherTokens(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db

	user := testutils.SetupUserData(db, "user@test.com", "oldpassword")
	t1 := database.Token{UserID: user.ID, Value: "t1", Type: database.TokenTypeResetPassword}
	testutils.MustExec(t, db.Save(&t1), "preparing t1")
	t2 := database.Token{UserID: user.ID, Value: "t2", Type: database.TokenTypeResetPassword}
	testutils.MustExec(t, db.Save(&t2), "preparing t2")

	if _, err := a.ResetPassword("t1", "newpassword"); err != nil {
		t.Fatal(fmt.Errorf("resetting password: %w", err))
	}

	_, err := a.ResetPassword("t2", "anotherpassword")
	assert.Equal(t, err, error(ErrInvalidToken), "error mismatch")
}

func TestRequestPasswordReset_ExpiresOldTokens(t *testing.T) {
	db := testutils.InitMemoryDB(t)
	a := NewTest()
	a.DB = db

	user := testutils.SetupUserData(db, "user@test.com", "oldpassword")
	old := database.Token{UserID: user.ID, Value: "old", Type: database.TokenTypeResetPassword}
	testutils.MustExec(t, db.Save(&old), "preparing old token")

	if err := a.RequestPasswordReset("user@test.com"); err != nil {
		t.Fatal(fmt.Errorf("requesting password reset: %w", err))
	}

	var unused []database.Token
	testutils.MustExec(t, db.Where("user_id = ? AND used_at IS NULL", user.ID).Find(&unused), "finding unused tokens")
	assert.Equal(t, len(unused), 1, "unused token count mismatch")
	assert.NotEqual(t, unused[0].Value, "old", "old token should be used")
}
