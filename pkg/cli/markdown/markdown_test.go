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

package markdown

import (
	"fmt"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
)

func TestRenderMarkdown(t *testing.T) {
	testCases := []struct {
		body     string
		expected string
	}{
		{body: "**bold**", expected: "<p><strong>bold</strong></p>\n"},
		{body: "line one\nline two", expected: "<p>line one<br>\nline two</p>\n"},
		{body: "- [x] done", expected: `<ul>` + "\n" + `<li><input checked="" disabled="" type="checkbox"> done</li>` + "\n</ul>\n"},
		{body: "<script>alert(1)</script>", expected: "<!-- raw HTML omitted -->\n"},
		{body: "[x](javascript:alert(1))", expected: `<p><a href="">x</a></p>` + "\n"},
		{body: "# One\n###### Six", expected: "<h1>One</h1>\n<h6>Six</h6>\n"},
		{body: "| a |\n| - |\n| b |", expected: `<div class="table-scroll"><table>` + "\n<thead>\n<tr>\n<th>a</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>b</td>\n</tr>\n</tbody>\n</table></div>\n"},
	}

	for idx, tc := range testCases {
		got, err := Render(tc.body)
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, string(got), tc.expected, fmt.Sprintf("result mismatch for case %d", idx))
	}
}
