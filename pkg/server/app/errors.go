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

import "github.com/dnote/dnote/pkg/validate"

type appError string

// BookNameError is an error for an invalid book name.
type BookNameError struct {
	err error
}

func (e BookNameError) Error() string  { return e.err.Error() }
func (e BookNameError) Public() string { return e.err.Error() }
func (e BookNameError) Unwrap() error  { return e.err }

func validateBookName(name string) error {
	if err := validate.BookName(name); err != nil {
		return BookNameError{err}
	}
	return nil
}

func (e appError) Error() string {
	return string(e)
}

func (e appError) Public() string {
	return string(e)
}

var (
	// ErrNotFound an error that indicates that the given resource is not found
	ErrNotFound appError = "not found"
	// ErrLoginInvalid is an error for invalid login
	ErrLoginInvalid appError = "Wrong email and password combination"

	// ErrDuplicateEmail is an error for duplicate email
	ErrDuplicateEmail appError = "duplicate email"
	// ErrEmailRequired is an error for missing email
	ErrEmailRequired appError = "Please enter an email"
	// ErrPasswordRequired is an error for missing email
	ErrPasswordRequired appError = "Please enter a password"
	// ErrPasswordTooShort is an error for short password
	ErrPasswordTooShort appError = "password should be longer than 8 characters"
	// ErrPasswordConfirmationMismatch is an error for password ans password confirmation not matching
	ErrPasswordConfirmationMismatch appError = "password confirmation does not match password"

	// ErrLoginRequired is an error for not authenticated
	ErrLoginRequired appError = "login required"

	// ErrBookUUIDRequired is an error for note missing book uuid
	ErrBookUUIDRequired appError = "book uuid required"
	// ErrDuplicateBook is an error for duplicate book
	ErrDuplicateBook appError = "duplicate book exists"

	// ErrEmptyUpdate is an error for empty update params
	ErrEmptyUpdate appError = "update is empty"

	// ErrInvalidUUID is an error for invalid uuid
	ErrInvalidUUID appError = "invalid uuid"

	// ErrInvalidSMTPConfig is an error for invalid SMTP configuration
	ErrInvalidSMTPConfig appError = "SMTP is not configured"
	// ErrPasswordResetUnavailable is an error for password reset when the server cannot send emails
	ErrPasswordResetUnavailable appError = "This server isn't set up to send emails, so your password can't be reset here. Ask the person who runs this server to reset it for you."

	// ErrInvalidToken is an error for invalid token
	ErrInvalidToken appError = "invalid token"
	// ErrMissingToken is an error for missing token
	ErrMissingToken appError = "missing token"
	// ErrExpiredToken is an error for missing token
	ErrExpiredToken appError = "This token has expired."

	// ErrPasswordResetTokenExpired is an error for expired password reset token
	ErrPasswordResetTokenExpired appError = "this link has been expired. Please request a new password reset link."
	// ErrInvalidPasswordChangeInput is an error for changing password
	ErrInvalidPasswordChangeInput appError = "Both current and new passwords are required to change the password."

	ErrInvalidPassword appError = "Invalid current password."
	// ErrAPITokenNameRequired is an error for an API token without a name
	ErrAPITokenNameRequired appError = "Please enter a token name."
	// ErrAPITokenNameTooLong is an error for an API token name exceeding the limit
	ErrAPITokenNameTooLong appError = "Token name is too long."
	// ErrAPITokenScopeRequired is an error for an API token without scopes
	ErrAPITokenScopeRequired appError = "Please choose at least one permission."
	// ErrInvalidAPITokenScope is an error for an unknown API token scope
	ErrInvalidAPITokenScope appError = "Invalid token permission."
	// ErrInvalidAPITokenName is an error for an API token name with control characters
	ErrInvalidAPITokenName appError = "Token name has invalid characters."
	// ErrAPITokenLimitReached is an error for a user with too many API tokens
	ErrAPITokenLimitReached appError = "You have too many tokens. Revoke one to create another."
	// ErrInvalidAPITokenExpiry is an error for an API token expiration out of range
	ErrInvalidAPITokenExpiry appError = "Invalid token expiration."

	// ErrEmailTooLong is an error for email length exceeding the limit
	ErrEmailTooLong appError = "Email is too long."

	// ErrInvalidWorkspaceName is an error for an invalid workspace name
	ErrInvalidWorkspaceName appError = "Workspace names can have lowercase letters, digits, - and _, start with a letter, and are at most 64 characters long."
	// ErrDuplicateWorkspace is an error for a workspace name that is taken
	ErrDuplicateWorkspace appError = "workspace already exists"
	// ErrWorkspaceNotFound is an error for a workspace that does not exist
	ErrWorkspaceNotFound appError = "workspace not found"
	// ErrRemoveDefaultWorkspace is an error for removing the default workspace
	ErrRemoveDefaultWorkspace appError = "The default workspace can't be removed."
	// ErrWorkspaceNotEmpty is an error for removing a workspace that has books
	ErrWorkspaceNotEmpty appError = "The workspace has books. Pass force=true to remove it with its books and notes."
	// ErrWorkspaceToken is an error for using a workspace's API token outside it
	ErrWorkspaceToken appError = "This token only works in its own workspace."

	// ErrUserHasExistingResources is an error for attempting to remove a user with existing notes or books
	ErrUserHasExistingResources appError = "cannot remove user with existing notes or books"
)
