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
	"github.com/dnote/dnote/pkg/fields"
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

func newFlags(args ...string) *Flags {
	var f Flags
	cmd := &cobra.Command{}
	f.Register(cmd, SortRelevance, SortNewest, SortOldest)
	if err := cmd.ParseFlags(args); err != nil {
		panic(err)
	}

	return &f
}

func TestParse(t *testing.T) {
	f := newFlags()
	assert.Equal(t, f.Changed(), false, "no flags should be changed")

	opts, err := f.Parse()
	assert.Equal(t, err, nil, "Parse should succeed")
	assert.DeepEqual(t, opts, Options{Sort: SortRelevance}, "default options mismatch")

	f = newFlags("--limit", "5", "--since", "2026-01-02T00:00:00Z", "--sort", "newest")
	assert.Equal(t, f.Changed(), true, "flags should be changed")

	opts, err = f.Parse()
	assert.Equal(t, err, nil, "Parse should succeed")
	assert.DeepEqual(t, opts, Options{Limit: 5, Since: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC).UnixNano(), Sort: SortNewest}, "options mismatch")
}

func TestParseInvalid(t *testing.T) {
	for _, args := range [][]string{
		{"--limit", "-1"},
		{"--sort", "random"},
		{"--since", "soon"},
		{"--where", "Bad=x"},
		{"--where", "=x"},
	} {
		f := newFlags(args...)
		_, err := f.Parse()
		assert.Equal(t, infra.IsUsageError(err), true, "should be a usage error for "+args[0])
	}
}

func TestParseWhere(t *testing.T) {
	f := newFlags("--where", "status=ready", "--where", "tags")
	assert.Equal(t, f.Changed(), true, "--where should count as changed")
	assert.Equal(t, f.ChangedOrder(), false, "--where is not an order flag")

	opts, err := f.Parse()
	assert.Equal(t, err, nil, "Parse should succeed")
	assert.DeepEqual(t, opts.Where, []fields.Condition{
		{Key: "status", Op: fields.OpEq, Value: "ready"},
		{Key: "tags", Op: fields.OpHas},
	}, "conditions mismatch")
}
