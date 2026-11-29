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

package validate

import (
	shared "github.com/dnote/dnote/pkg/validate"
	"github.com/pkg/errors"
)

var reservedBookNames = []string{"trash", "conflicts"}

// ErrBookNameReserved is an error incidating that the specified book name is reserved
var ErrBookNameReserved = errors.New("The book name is reserved")

// Errors for book names that the server also rejects.
var (
	ErrBookNameNumeric   = shared.ErrBookNameNumeric
	ErrBookNameHasSpace  = shared.ErrBookNameHasSpace
	ErrBookNameEmpty     = shared.ErrBookNameEmpty
	ErrBookNameMultiline = shared.ErrBookNameMultiline
)

func isReservedName(name string) bool {
	for _, n := range reservedBookNames {
		if name == n {
			return true
		}
	}

	return false
}

// BookName validates a book name
func BookName(name string) error {
	if isReservedName(name) {
		return ErrBookNameReserved
	}

	return shared.BookName(name)
}
