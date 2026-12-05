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
	"strings"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
)

func TestWorkspaceName(t *testing.T) {
	testCases := []struct {
		input    string
		expected bool
	}{
		{"diva", true},
		{"default", true},
		{"rogg-tasks", true},
		{"a_1", true},
		{"a", true},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
		{"", false},
		{"1diva", false},
		{"-diva", false},
		{"_diva", false},
		{"Diva", false},
		{"di va", false},
		{"di.va", false},
		{"../diva", false},
		{"diva/x", false},
		{"日本", false},
		{"diva\n", false},
	}

	for _, tc := range testCases {
		assert.Equal(t, WorkspaceName(tc.input), tc.expected, fmt.Sprintf("result for %q", tc.input))
	}
}
