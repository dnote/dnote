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

// Package validate has validation shared by the CLI and the server.
package validate

import (
	"errors"
	"regexp"
	"strings"
)

var (
	// ErrBookNameEmpty is an error for an empty book name.
	ErrBookNameEmpty = errors.New("The book name is empty")
	// ErrBookNameNumeric is an error for a book name that only contains numbers.
	ErrBookNameNumeric = errors.New("The book name cannot contain only numbers")
	// ErrBookNameHasSpace is an error for a book name that has any space.
	ErrBookNameHasSpace = errors.New("The book name cannot contain spaces")
	// ErrBookNameMultiline is an error for a book name that has line breaks.
	ErrBookNameMultiline = errors.New("The book name contains multiple lines")
	// ErrBookNameUUID is an error for a book name that is a uuid.
	ErrBookNameUUID = errors.New("The book name cannot be a uuid")
)

var regexNumber = regexp.MustCompile(`^\d+$`)

var regexUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsUUID reports whether s is a uuid in the standard form.
func IsUUID(s string) bool {
	return regexUUID.MatchString(s)
}

// BookName returns an error if name is not a valid book name.
func BookName(name string) error {
	if name == "" {
		return ErrBookNameEmpty
	}
	if regexNumber.MatchString(name) {
		return ErrBookNameNumeric
	}
	if strings.Contains(name, " ") {
		return ErrBookNameHasSpace
	}
	if strings.ContainsAny(name, "\r\n") {
		return ErrBookNameMultiline
	}
	if IsUUID(name) {
		return ErrBookNameUUID
	}

	return nil
}
