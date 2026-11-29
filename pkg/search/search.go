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

// Package search builds SQLite FTS5 queries from the words a user searches for.
package search

import (
	"strings"
	"unicode/utf8"
)

// MinTrigramRunes is the shortest word the trigram index can match.
const MinTrigramRunes = 3

// EscapeQuery quotes each word in s so FTS5 matches it as plain text.
func EscapeQuery(s string) string {
	var terms []string
	for _, w := range strings.Fields(s) {
		terms = append(terms, `"`+strings.ReplaceAll(w, `"`, `""`)+`"`)
	}

	return strings.Join(terms, " ")
}

// CanMatchPartially reports whether every word in s is long enough for the
// trigram index.
func CanMatchPartially(s string) bool {
	words := strings.Fields(s)
	if len(words) == 0 {
		return false
	}

	for _, w := range words {
		if utf8.RuneCountInString(w) < MinTrigramRunes {
			return false
		}
	}

	return true
}
