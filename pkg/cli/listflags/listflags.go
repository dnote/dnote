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

// Package listflags parses the --limit, --since, and --sort flags shared by
// commands that list notes.
package listflags

import (
	"slices"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/fields"
	"github.com/spf13/cobra"
)

// Sort orders
const (
	SortOldest    = "oldest"
	SortNewest    = "newest"
	SortRelevance = "relevance"
)

var sortDescriptions = map[string]string{
	SortOldest:    "oldest (first added first)",
	SortNewest:    "newest (last added first)",
	SortRelevance: "relevance (best match first)",
}

// Options holds the parsed flags.
type Options struct {
	// Limit is the maximum number of notes to list. 0 means no limit.
	Limit int
	// Since is a unix nanosecond timestamp. Only notes added or edited at
	// or after it are listed. 0 means no filter.
	Since int64
	// Sort is one of the Sort constants.
	Sort string
	// Where are conditions on fields that every listed note must match.
	Where []fields.Condition
}

// Flags holds the raw flag values.
type Flags struct {
	Limit int
	Since string
	Sort  string
	Where []string

	sorts []string
	cmd   *cobra.Command
}

// Register adds the flags to cmd. The first of sorts is the default order.
func (f *Flags) Register(cmd *cobra.Command, sorts ...string) {
	f.sorts = sorts
	f.cmd = cmd

	fs := cmd.Flags()
	fs.IntVar(&f.Limit, "limit", 0, "list at most this many notes")
	fs.StringVar(&f.Since, "since", "", "list notes added or edited since an RFC 3339 time, like 2026-01-02T15:04:05Z")
	descs := []string{}
	for _, s := range sorts {
		descs = append(descs, sortDescriptions[s])
	}

	fs.StringVar(&f.Sort, "sort", sorts[0], "order of the notes: "+strings.Join(descs, ", "))
	fs.StringArrayVar(&f.Where, "where", nil, "only list notes whose fields match key=value, key!=value, or key (has the field). Repeatable: all must match")
}

// Changed reports whether any of the flags were given on the command line.
func (f *Flags) Changed() bool {
	return f.ChangedOrder() || f.cmd.Flags().Changed("where")
}

// ChangedOrder reports whether --limit, --since or --sort were given.
func (f *Flags) ChangedOrder() bool {
	fs := f.cmd.Flags()
	return fs.Changed("limit") || fs.Changed("since") || fs.Changed("sort")
}

// Parse validates the flags.
func (f *Flags) Parse() (Options, error) {
	if f.Limit < 0 {
		return Options{}, infra.Usagef("--limit must not be negative")
	}

	if !contains(f.sorts, f.Sort) {
		return Options{}, infra.Usagef("--sort must be one of: %s", strings.Join(f.sorts, ", "))
	}

	where, err := fields.ParseConditions(f.Where)
	if err != nil {
		return Options{}, infra.Usagef("--where: %s", err)
	}

	opts := Options{Limit: f.Limit, Sort: f.Sort, Where: where}

	if f.Since != "" {
		t, err := ParseSince(f.Since)
		if err != nil {
			return Options{}, err
		}

		opts.Since = t.UnixNano()
	}

	return opts, nil
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

// ParseSince parses an RFC 3339 time, like 2026-01-02T15:04:05Z.
func ParseSince(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, infra.Usagef("invalid --since %q. Use an RFC 3339 time, like 2026-01-02T15:04:05Z", s)
	}

	return t, nil
}
