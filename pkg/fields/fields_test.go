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

package fields

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) Fields {
	t.Helper()
	f, err := Parse(s)
	if err != nil {
		t.Fatalf("parsing %s: %v", s, err)
	}
	return f
}

func TestParseAndString(t *testing.T) {
	testCases := []struct {
		in   string
		want string
	}{
		{"", "{}"},
		{"{}", "{}"},
		{"null", "{}"},
		{`{"status":"done"}`, `{"status":"done"}`},
		{`{"tags":["b","a","b"],"status":"x"}`, `{"status":"x","tags":["b","a"]}`},
		{`{"tags":[]}`, `{"tags":[]}`},
		{`{"note":"<a> & b"}`, `{"note":"<a> & b"}`},
	}

	for _, tc := range testCases {
		t.Run(tc.in, func(t *testing.T) {
			f := mustParse(t, tc.in)
			if got := f.String(); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestParseInvalid(t *testing.T) {
	for _, in := range []string{`[]`, `{"a":1}`, `{"a":{"b":"c"}}`, `{"a":[1]}`, `{"a":true}`, `nope`} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%s): expected an error", in)
		}
	}
}

func TestValidate(t *testing.T) {
	many := Fields{}
	for i := 0; i <= MaxKeys; i++ {
		many[fmt.Sprintf("k%d", i)] = String("v")
	}
	var items []string
	for i := 0; i <= MaxItems; i++ {
		items = append(items, fmt.Sprintf("i%d", i))
	}

	testCases := []struct {
		name string
		f    Fields
		ok   bool
	}{
		{"empty", Fields{}, true},
		{"string", Fields{"status": String("done")}, true},
		{"list", Fields{"tags": List("a", "b")}, true},
		{"key with digits, dash and underscore", Fields{"a1_b-c": String("")}, true},
		{"uppercase key", Fields{"Status": String("x")}, false},
		{"key starting with a digit", Fields{"1a": String("x")}, false},
		{"empty key", Fields{"": String("x")}, false},
		{"key too long", Fields{"a" + strings.Repeat("b", MaxKeyLen): String("x")}, false},
		{"value too long", Fields{"a": String(strings.Repeat("x", MaxValueLen+1))}, false},
		{"item too long", Fields{"a": List(strings.Repeat("x", MaxValueLen+1))}, false},
		{"empty list", Fields{"a": List()}, false},
		{"too many items", Fields{"a": List(items...)}, false},
		{"too many keys", many, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.f.Validate()
			if (err == nil) != tc.ok {
				t.Errorf("Validate() = %v, want ok %v", err, tc.ok)
			}
		})
	}
}

func TestPatchJSON(t *testing.T) {
	var p Patch
	if err := json.Unmarshal([]byte(`{"fields":{"status":"done","old":null,"tags":["a"]},"add":{"x":["1"]},"remove":{"y":["2"]}}`), &p); err != nil {
		t.Fatal(err)
	}

	if p.Set["old"] != nil {
		t.Errorf("null should decode to a nil value")
	}
	if _, ok := p.Set["old"]; !ok {
		t.Errorf("null should keep the key")
	}

	got := Apply(Fields{"old": String("o"), "x": List("0"), "y": List("2", "3")}, p)
	if want := `{"status":"done","tags":["a"],"x":["0","1"],"y":["3"]}`; got.String() != want {
		t.Errorf("got %s, want %s", got, want)
	}

	b, err := json.Marshal(Patch{Set: map[string]*Value{"a": nil}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"fields":{"a":null}}`; string(b) != want {
		t.Errorf("got %s, want %s", b, want)
	}
}

func TestApply(t *testing.T) {
	str := func(s string) *Value { v := String(s); return &v }

	testCases := []struct {
		name string
		f    string
		p    Patch
		want string
	}{
		{"set new", `{}`, Patch{Set: map[string]*Value{"a": str("1")}}, `{"a":"1"}`},
		{"set replaces", `{"a":["x"]}`, Patch{Set: map[string]*Value{"a": str("1")}}, `{"a":"1"}`},
		{"unset", `{"a":"1","b":"2"}`, Patch{Set: map[string]*Value{"a": nil}}, `{"b":"2"}`},
		{"unset missing", `{}`, Patch{Set: map[string]*Value{"a": nil}}, `{}`},
		{"add creates a list", `{}`, Patch{Add: map[string][]string{"t": {"a", "b"}}}, `{"t":["a","b"]}`},
		{"add appends without duplicates", `{"t":["a"]}`, Patch{Add: map[string][]string{"t": {"b", "a"}}}, `{"t":["a","b"]}`},
		{"add to a string makes a list", `{"t":"a"}`, Patch{Add: map[string][]string{"t": {"b"}}}, `{"t":["a","b"]}`},
		{"add nothing", `{}`, Patch{Add: map[string][]string{"t": {}}}, `{}`},
		{"remove items", `{"t":["a","b","c"]}`, Patch{Remove: map[string][]string{"t": {"b", "z"}}}, `{"t":["a","c"]}`},
		{"remove last item removes the key", `{"t":["a"]}`, Patch{Remove: map[string][]string{"t": {"a"}}}, `{}`},
		{"remove a matching string", `{"t":"a"}`, Patch{Remove: map[string][]string{"t": {"a"}}}, `{}`},
		{"remove a different string", `{"t":"a"}`, Patch{Remove: map[string][]string{"t": {"b"}}}, `{"t":"a"}`},
		{"remove from missing", `{}`, Patch{Remove: map[string][]string{"t": {"b"}}}, `{}`},
		{"set then add", `{}`, Patch{Set: map[string]*Value{"t": str("a")}, Add: map[string][]string{"t": {"b"}}}, `{"t":["a","b"]}`},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := mustParse(t, tc.f)
			before := f.String()

			got := Apply(f, tc.p)
			if got.String() != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
			if f.String() != before {
				t.Errorf("Apply changed its input: %s", f)
			}
		})
	}
}

func TestDiff(t *testing.T) {
	testCases := []struct {
		name string
		base string
		cur  string
		want string
	}{
		{"equal", `{"a":"1","t":["x"]}`, `{"a":"1","t":["x"]}`, `{}`},
		{"added key", `{}`, `{"a":"1"}`, `{"fields":{"a":"1"}}`},
		{"removed key", `{"a":"1"}`, `{}`, `{"fields":{"a":null}}`},
		{"changed string", `{"a":"1"}`, `{"a":"2"}`, `{"fields":{"a":"2"}}`},
		{"string to list", `{"a":"1"}`, `{"a":["1"]}`, `{"fields":{"a":["1"]}}`},
		{"list items added and removed", `{"t":["a","b"]}`, `{"t":["a","c"]}`, `{"add":{"t":["c"]},"remove":{"t":["b"]}}`},
		{"list reordered", `{"t":["a","b"]}`, `{"t":["b","a"]}`, `{"fields":{"t":["b","a"]}}`},
		{"list item inserted in the middle", `{"t":["a","c"]}`, `{"t":["a","b","c"]}`, `{"fields":{"t":["a","b","c"]}}`},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			base := mustParse(t, tc.base)
			cur := mustParse(t, tc.cur)

			p := Diff(base, cur)
			b, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.want {
				t.Errorf("got %s, want %s", b, tc.want)
			}
			if got := Apply(base, p); !got.Equal(cur) {
				t.Errorf("Apply(base, Diff(base, cur)) = %s, want %s", got, cur)
			}
		})
	}
}

func TestMerge(t *testing.T) {
	testCases := []struct {
		name      string
		base      string
		local     string
		server    string
		want      string
		conflicts []string
	}{
		{"nothing changed", `{"a":"1"}`, `{"a":"1"}`, `{"a":"1"}`, `{"a":"1"}`, nil},
		{"only server changed", `{"a":"1"}`, `{"a":"1"}`, `{"a":"2","b":"3"}`, `{"a":"2","b":"3"}`, nil},
		{"only local changed", `{"a":"1"}`, `{"a":"2","b":"3"}`, `{"a":"1"}`, `{"a":"2","b":"3"}`, nil},
		{"different keys changed", `{"a":"1","b":"1"}`, `{"a":"2","b":"1"}`, `{"a":"1","b":"2"}`, `{"a":"2","b":"2"}`, nil},
		{"same change on both", `{"a":"1"}`, `{"a":"2"}`, `{"a":"2"}`, `{"a":"2"}`, nil},
		{"only server removed", `{"a":"1"}`, `{"a":"1"}`, `{}`, `{}`, nil},
		{"only local removed", `{"a":"1"}`, `{}`, `{"a":"1"}`, `{}`, nil},
		{"both removed", `{"a":"1"}`, `{}`, `{}`, `{}`, nil},
		{"conflict: server wins", `{"a":"1"}`, `{"a":"2"}`, `{"a":"3"}`, `{"a":"3"}`, []string{"a: 2 | a: 3"}},
		{"conflict: both added", `{}`, `{"a":"2"}`, `{"a":"3"}`, `{"a":"3"}`, []string{"a: 2 | a: 3"}},
		{"conflict: local removed, server changed", `{"a":"1"}`, `{}`, `{"a":"3"}`, `{"a":"3"}`, []string{"a: (removed) | a: 3"}},
		{"conflict: local changed, server removed", `{"a":"1"}`, `{"a":"2"}`, `{}`, `{}`, []string{"a: 2 | a: (removed)"}},
		{"lists merge as sets", `{"t":["a","b"]}`, `{"t":["a","b","c"]}`, `{"t":["b","d"]}`, `{"t":["b","d","c"]}`, nil},
		{"lists: both remove", `{"t":["a","b"]}`, `{"t":["b"]}`, `{"t":["a"]}`, `{}`, nil},
		{"lists: both add from nothing", `{}`, `{"t":["a"]}`, `{"t":["b"]}`, `{"t":["b","a"]}`, nil},
		{"list against string", `{"t":["a"]}`, `{"t":["a","b"]}`, `{"t":"x"}`, `{"t":"x"}`, []string{"t: a, b | t: x"}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, conflicts := Merge(mustParse(t, tc.base), mustParse(t, tc.local), mustParse(t, tc.server))
			if got.String() != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}

			var gotConflicts []string
			for _, c := range conflicts {
				gotConflicts = append(gotConflicts, Format(c.Key, c.Local)+" | "+Format(c.Key, c.Server))
			}
			if strings.Join(gotConflicts, "\n") != strings.Join(tc.conflicts, "\n") {
				t.Errorf("conflicts: got %q, want %q", gotConflicts, tc.conflicts)
			}
		})
	}
}

// randomFields returns small random fields over a few keys and items, so
// that random edits collide often.
func randomFields(r *rand.Rand) Fields {
	ret := Fields{}
	for _, k := range []string{"a", "b", "c"} {
		switch r.Intn(3) {
		case 0:
		case 1:
			ret[k] = String([]string{"x", "y", "z"}[r.Intn(3)])
		case 2:
			var items []string
			for _, item := range []string{"p", "q", "r", "s"} {
				if r.Intn(2) == 0 {
					items = append(items, item)
				}
			}
			if len(items) > 0 {
				ret[k] = List(items...)
			}
		}
	}
	return ret
}

func TestDiffApplyProperty(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 20000; i++ {
		base, cur := randomFields(r), randomFields(r)
		if got := Apply(base, Diff(base, cur)); !got.Equal(cur) {
			t.Fatalf("base %s, cur %s: Apply(base, Diff) = %s", base, cur, got)
		}
	}
}

func TestMergeProperty(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for i := 0; i < 20000; i++ {
		base, local, server := randomFields(r), randomFields(r), randomFields(r)

		got, conflicts := Merge(base, local, server)
		if err := got.Validate(); err != nil {
			t.Fatalf("merge of %s, %s, %s is invalid: %v", base, local, server, err)
		}

		// Nothing changed locally: the server's fields win, without conflicts.
		if got2, c := Merge(base, base, server); !got2.Equal(server) || len(c) != 0 {
			t.Fatalf("Merge(base, base, server) = %s, %v; want %s", got2, c, server)
		}
		// Nothing changed on the server: the local fields win, without conflicts.
		if got2, c := Merge(base, local, base); !got2.Equal(local) || len(c) != 0 {
			t.Fatalf("Merge(base, local, base) = %s, %v; want %s", got2, c, local)
		}

		// Every key that ends up different from the local value is either a
		// change from the server, or a reported conflict: no local change is
		// dropped silently.
		reported := map[string]bool{}
		for _, c := range conflicts {
			reported[c.Key] = true
		}
		for k, lv := range local {
			bv, inBase := base[k]
			localChanged := !inBase || !bv.Equal(lv)
			if !localChanged || reported[k] {
				continue
			}

			gv, ok := got[k]
			if lv.IsList() && (!ok || gv.IsList()) {
				// Lists merge as sets: every item added locally is kept.
				for _, item := range minus(lv.items, bv.items) {
					if !ok || !contains(gv.items, item) {
						t.Fatalf("merge of %s, %s, %s dropped local item %s of %s: got %s", base, local, server, item, k, got)
					}
				}
				continue
			}
			if !ok || !gv.Equal(lv) {
				t.Fatalf("merge of %s, %s, %s dropped the local change to %s without a conflict: got %s", base, local, server, k, got)
			}
		}
		for k := range base {
			if _, inLocal := local[k]; inLocal || reported[k] {
				continue
			}
			// Removed locally: it must stay removed, unless the server changed it (a conflict, reported above).
			if _, ok := got[k]; ok {
				t.Fatalf("merge of %s, %s, %s brought back %s, removed locally, without a conflict: got %s", base, local, server, k, got)
			}
		}
	}
}

func contains(items []string, item string) bool {
	for _, i := range items {
		if i == item {
			return true
		}
	}
	return false
}
