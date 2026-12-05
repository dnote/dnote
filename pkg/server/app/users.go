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
	"errors"
	"fmt"
	"time"

	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"github.com/dnote/dnote/pkg/server/log"
	"github.com/dnote/dnote/pkg/server/token"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// validatePassword validates a password
func validatePassword(password string) error {
	if len(password) < 8 {
		return ErrPasswordTooShort
	}

	return nil
}

// TouchLastLoginAt updates the last login timestamp
func (a *App) TouchLastLoginAt(user database.User, tx *gorm.DB) error {
	t := a.Clock.Now()
	if err := tx.Model(&user).Update("last_login_at", &t).Error; err != nil {
		return fmt.Errorf("updating last_login_at: %w", err)
	}

	return nil
}

// CreateUser creates a user
func (a *App) CreateUser(email, password string, passwordConfirmation string) (database.User, error) {
	if email == "" {
		return database.User{}, ErrEmailRequired
	}

	if err := validatePassword(password); err != nil {
		return database.User{}, err
	}

	if password != passwordConfirmation {
		return database.User{}, ErrPasswordConfirmationMismatch
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return database.User{}, fmt.Errorf("hashing password: %w", err)
	}

	uuid, err := helpers.GenUUID()
	if err != nil {
		return database.User{}, fmt.Errorf("generating UUID: %w", err)
	}

	user := database.User{
		UUID:     uuid,
		Email:    database.ToNullString(email),
		Password: database.ToNullString(string(hashedPassword)),
	}

	err = a.DB.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&database.User{}).Where("email = ?", email).Count(&count).Error; err != nil {
			return fmt.Errorf("counting user: %w", err)
		}
		if count > 0 {
			return ErrDuplicateEmail
		}

		if err := tx.Save(&user).Error; err != nil {
			return fmt.Errorf("saving user: %w", err)
		}

		if err := a.TouchLastLoginAt(user, tx); err != nil {
			return fmt.Errorf("updating last login: %w", err)
		}

		return nil
	})
	if err != nil {
		return database.User{}, err
	}

	return user, nil
}

// GetUserByEmail finds a user by email
func (a *App) GetUserByEmail(email string) (*database.User, error) {
	var user database.User
	err := a.DB.Where("email = ?", email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}

	return &user, nil
}

// HasUsers reports whether any user exists.
func (a *App) HasUsers() (bool, error) {
	var count int64
	if err := a.DB.Model(&database.User{}).Limit(1).Count(&count).Error; err != nil {
		return false, fmt.Errorf("counting users: %w", err)
	}

	return count > 0, nil
}

// GetAllUsers retrieves all users from the database
func (a *App) GetAllUsers() ([]database.User, error) {
	var users []database.User
	err := a.DB.Find(&users).Error
	if err != nil {
		return nil, fmt.Errorf("finding users: %w", err)
	}

	return users, nil
}

// Authenticate authenticates a user
func (a *App) Authenticate(email, password string) (*database.User, error) {
	user, err := a.GetUserByEmail(email)
	if err != nil {
		return nil, err
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.Password.String), []byte(password))
	if err != nil {
		return nil, ErrLoginInvalid
	}

	return user, nil
}

// UpdateUserPassword updates a user's password with validation
func UpdateUserPassword(db *gorm.DB, user *database.User, newPassword string) error {
	// Validate password
	if err := validatePassword(newPassword); err != nil {
		return err
	}

	// Hash the password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hashing password: %w", err)
	}

	// Update the password
	if err := db.Model(&user).Update("password", string(hashedPassword)).Error; err != nil {
		return fmt.Errorf("updating password: %w", err)
	}

	return nil
}

// RemoveUser removes a user from the system
// Returns an error if the user has any notes or books
func (a *App) RemoveUser(email string) error {
	// Find the user
	user, err := a.GetUserByEmail(email)
	if err != nil {
		return err
	}

	// Check if user has any notes
	var noteCount int64
	if err := a.DB.Model(&database.Note{}).Where("user_id = ? AND deleted = ?", user.ID, false).Count(&noteCount).Error; err != nil {
		return fmt.Errorf("counting notes: %w", err)
	}
	if noteCount > 0 {
		return ErrUserHasExistingResources
	}

	// Check if user has any books
	var bookCount int64
	if err := a.DB.Model(&database.Book{}).Where("user_id = ? AND deleted = ?", user.ID, false).Count(&bookCount).Error; err != nil {
		return fmt.Errorf("counting books: %w", err)
	}
	if bookCount > 0 {
		return ErrUserHasExistingResources
	}

	// Delete the user with their sessions and API tokens, so that they cannot
	// authenticate as another user who later gets the same id.
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", user.ID).Delete(&database.Session{}).Error; err != nil {
			return fmt.Errorf("deleting sessions: %w", err)
		}
		if err := tx.Where("user_id = ?", user.ID).Delete(&database.APIToken{}).Error; err != nil {
			return fmt.Errorf("deleting API tokens: %w", err)
		}
		if err := tx.Where("user_id = ?", user.ID).Delete(&database.Workspace{}).Error; err != nil {
			return fmt.Errorf("deleting workspaces: %w", err)
		}
		if err := tx.Delete(&user).Error; err != nil {
			return fmt.Errorf("deleting user: %w", err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	return nil
}

// SignIn signs in a user
func (a *App) SignIn(user *database.User, userAgent, ipAddress string) (*database.Session, error) {
	err := a.TouchLastLoginAt(*user, a.DB)
	if err != nil {
		log.ErrorWrap(err, "touching login timestamp")
	}

	session, err := a.CreateSession(user.ID, userAgent, ipAddress)
	if err != nil {
		return nil, fmt.Errorf("creating session: %w", err)
	}

	return &session, nil
}

// RequestPasswordReset creates a password reset token for the user with the
// email and sends it in an email. It does nothing if no user has the email.
func (a *App) RequestPasswordReset(email string) error {
	if email == "" {
		return ErrEmailRequired
	}

	var user database.User
	err := a.DB.Where("email = ?", email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	} else if err != nil {
		return fmt.Errorf("finding user: %w", err)
	}

	var resetToken database.Token
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := expireResetTokens(tx, user.ID); err != nil {
			return err
		}

		var err error
		resetToken, err = token.Create(tx, user.ID, database.TokenTypeResetPassword)
		if err != nil {
			return fmt.Errorf("generating token: %w", err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	if err := a.SendPasswordResetEmail(user.Email.String, resetToken.Value); err != nil {
		return fmt.Errorf("sending password reset email: %w", err)
	}

	return nil
}

// expireResetTokens marks the user's unused password reset tokens as used.
func expireResetTokens(tx *gorm.DB, userID int) error {
	err := tx.Model(&database.Token{}).
		Where("user_id = ? AND type = ? AND used_at IS NULL", userID, database.TokenTypeResetPassword).
		Update("used_at", time.Now()).Error
	if err != nil {
		return fmt.Errorf("expiring password reset tokens: %w", err)
	}

	return nil
}

// passwordResetTokenTTL is how long a password reset token can be used.
const passwordResetTokenTTL = 10 * time.Minute

// ResetPassword sets a new password using a password reset token and signs
// out all of the user's sessions. It returns the user.
func (a *App) ResetPassword(tokenValue, password string) (database.User, error) {
	var resetToken database.Token
	err := a.DB.Where("value = ? AND type = ? AND used_at IS NULL", tokenValue, database.TokenTypeResetPassword).First(&resetToken).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return database.User{}, ErrInvalidToken
	} else if err != nil {
		return database.User{}, fmt.Errorf("finding token: %w", err)
	}

	if time.Since(resetToken.CreatedAt) > passwordResetTokenTTL {
		return database.User{}, ErrPasswordResetTokenExpired
	}

	var user database.User
	if err := a.DB.Where("id = ?", resetToken.UserID).First(&user).Error; err != nil {
		return database.User{}, fmt.Errorf("finding user: %w", err)
	}

	err = a.DB.Transaction(func(tx *gorm.DB) error {
		// Mark the token used only if it is still unused, so that it works once.
		res := tx.Model(&database.Token{}).Where("id = ? AND used_at IS NULL", resetToken.ID).Update("used_at", time.Now())
		if res.Error != nil {
			return fmt.Errorf("updating password reset token: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrInvalidToken
		}
		if err := expireResetTokens(tx, user.ID); err != nil {
			return err
		}

		if err := UpdateUserPassword(tx, &user, password); err != nil {
			return fmt.Errorf("updating password: %w", err)
		}

		if err := a.DeleteUserSessions(tx, user.ID); err != nil {
			return fmt.Errorf("deleting user sessions: %w", err)
		}

		return nil
	})
	if err != nil {
		return database.User{}, err
	}

	return user, nil
}
