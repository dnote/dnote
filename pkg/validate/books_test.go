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

package validate

import (
	"fmt"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
)

func TestBookName(t *testing.T) {
	testCases := []struct {
		input    string
		expected error
	}{
		{"javascript", nil},
		{"node.js", nil},
		{"+123", nil},
		{"-123", nil},
		{"日本語", nil},
		{"trash", nil},
		{"conflicts", nil},
		{"", ErrBookNameEmpty},
		{"123", ErrBookNameNumeric},
		{"0", ErrBookNameNumeric},
		{"foo bar", ErrBookNameHasSpace},
		{" javascript", ErrBookNameHasSpace},
		{"javascript (1)", ErrBookNameHasSpace},
		{"\n", ErrBookNameMultiline},
		{"foo\nbar", ErrBookNameMultiline},
		{"foo\r\n", ErrBookNameMultiline},
		{"foo\r", ErrBookNameMultiline},
		{"5ab7d8bd-11da-42ed-af75-cf1db8f46f8b", ErrBookNameUUID},
		{"5AB7D8BD-11DA-42ED-AF75-CF1DB8F46F8B", ErrBookNameUUID},
		{"5ab7d8bd-11da-42ed-af75-cf1db8f46f8b_1", nil},
		{"5ab7d8bd11da42edaf75cf1db8f46f8b", nil},
	}

	for _, tc := range testCases {
		assert.Equal(t, BookName(tc.input), tc.expected, fmt.Sprintf("result for %q", tc.input))
	}
}
