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

package search

import (
	"testing"

	"github.com/dnote/dnote/pkg/assert"
)

func TestEscapeQuery(t *testing.T) {
	testCases := []struct {
		input    string
		expected string
	}{
		{"", ""},
		{"a bc", `"a" "bc"`},
		{"  disk\tusage ", `"disk" "usage"`},
		{`moon "x`, `"moon" """x"`},
		{"NOT AND", `"NOT" "AND"`},
		{"東京 タワー", `"東京" "タワー"`},
	}

	for _, tc := range testCases {
		assert.Equal(t, EscapeQuery(tc.input), tc.expected, "query mismatch for "+tc.input)
	}
}

func TestCanMatchPartially(t *testing.T) {
	testCases := []struct {
		input    string
		expected bool
	}{
		{"", false},
		{"   ", false},
		{"book", true},
		{"abc", true},
		{"ab", false},
		{"book ab", false},
		{"東京タ", true},
		{"東京", false},
	}

	for _, tc := range testCases {
		assert.Equal(t, CanMatchPartially(tc.input), tc.expected, "mismatch for "+tc.input)
	}
}
