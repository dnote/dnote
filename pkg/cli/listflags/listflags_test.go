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

package listflags

import (
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/spf13/cobra"
)

func TestParseSince(t *testing.T) {
	got, err := ParseSince("2026-01-02T15:04:05Z")
	assert.Equal(t, err, nil, "ParseSince should succeed")
	assert.Equal(t, got.Equal(time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC)), true, "time mismatch")
}

func TestParseSinceInvalid(t *testing.T) {
	for _, input := range []string{"yesterday", "7d", "2026-01-02", "2026-13-01T00:00:00Z"} {
		t.Run(input, func(t *testing.T) {
			_, err := ParseSince(input)
			assert.Equal(t, infra.IsUsageError(err), true, "should be a usage error")
		})
	}
}

func newFlags(args ...string) (*Flags, *cobra.Command) {
	var f Flags
	cmd := &cobra.Command{}
	f.Register(cmd, SortRelevance, SortNewest, SortOldest)
	if err := cmd.ParseFlags(args); err != nil {
		panic(err)
	}

	return &f, cmd
}

func TestParse(t *testing.T) {
	f, cmd := newFlags()
	assert.Equal(t, Changed(cmd), false, "no flags should be changed")

	opts, err := f.Parse()
	assert.Equal(t, err, nil, "Parse should succeed")
	assert.Equal(t, opts, Options{Sort: SortRelevance}, "default options mismatch")

	f, cmd = newFlags("--limit", "5", "--since", "2026-01-02T00:00:00Z", "--sort", "newest")
	assert.Equal(t, Changed(cmd), true, "flags should be changed")

	opts, err = f.Parse()
	assert.Equal(t, err, nil, "Parse should succeed")
	assert.Equal(t, opts, Options{Limit: 5, Since: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC).UnixNano(), Sort: SortNewest}, "options mismatch")
}

func TestParseInvalid(t *testing.T) {
	for _, args := range [][]string{
		{"--limit", "-1"},
		{"--sort", "random"},
		{"--since", "soon"},
	} {
		f, _ := newFlags(args...)
		_, err := f.Parse()
		assert.Equal(t, infra.IsUsageError(err), true, "should be a usage error for "+args[0])
	}
}
