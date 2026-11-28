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

package edit

import (
	"testing"

	"github.com/dnote/dnote/pkg/assert"
)

func TestAppendBody(t *testing.T) {
	testCases := []struct {
		body     string
		text     string
		expected string
	}{
		{"", "new", "new"},
		{"old", "new", "old\nnew"},
		{"old\n", "new", "old\nnew"},
		{"東京", "大阪", "東京\n大阪"},
	}

	for _, tc := range testCases {
		assert.Equal(t, appendBody(tc.body, tc.text), tc.expected, "result mismatch for "+tc.body)
	}
}
