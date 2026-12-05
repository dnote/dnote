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
	"database/sql"
	"fmt"
	"math/rand"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestParseCondition(t *testing.T) {
	cases := []struct {
		in   string
		want Condition
		err  bool
	}{
		{"status=ready", Condition{"status", OpEq, "ready"}, false},
		{"status!=done", Condition{"status", OpNe, "done"}, false},
		{"branch", Condition{"branch", OpHas, ""}, false},
		{"url=a=b", Condition{"url", OpEq, "a=b"}, false},
		{"status=", Condition{"status", OpEq, ""}, false},
		{"Status=x", Condition{}, true},
		{"=x", Condition{}, true},
		{"", Condition{}, true},
	}
	for _, tc := range cases {
		got, err := ParseCondition(tc.in)
		if (err != nil) != tc.err {
			t.Errorf("%q: err %v, want error %v", tc.in, err, tc.err)
			continue
		}
		if got != tc.want {
			t.Errorf("%q: got %+v, want %+v", tc.in, got, tc.want)
		}
		if err == nil && got.String() != tc.in {
			t.Errorf("%q: String() = %q", tc.in, got.String())
		}
	}
}

func TestConditionMatch(t *testing.T) {
	f := Fields{"status": String("ready"), "tags": List("bgp", "fsm")}

	cases := map[string]bool{
		"status=ready": true,
		"status=done":  false,
		"status!=done": true,
		"status!=read": true,
		"tags=bgp":     true,
		"tags=rib":     false,
		"tags!=bgp":    false,
		"tags":         true,
		"owner":        false,
		"owner!=me":    true,
		"owner=":       false,
	}
	for s, want := range cases {
		c, err := ParseCondition(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Match(f); got != want {
			t.Errorf("%s: got %v, want %v", s, got, want)
		}
	}
}

// TestSQLMatchesMatch checks that the SQL filter selects exactly the notes
// that Match accepts, on random notes and conditions.
func TestSQLMatchesMatch(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, q := range []string{
		"CREATE TABLE notes (id integer PRIMARY KEY, fields text NOT NULL)",
		"CREATE TABLE fv (note_id integer, key text, value text)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	r := rand.New(rand.NewSource(1))
	keys := []string{"a", "b", "c"}
	values := []string{"x", "y", "z"}

	var notes []Fields
	for i := range 200 {
		f := Fields{}
		for _, k := range keys {
			switch r.Intn(3) {
			case 1:
				f[k] = String(values[r.Intn(3)])
			case 2:
				f[k] = List(values[r.Intn(3)], values[r.Intn(3)])
			}
		}
		notes = append(notes, f)

		if _, err := db.Exec("INSERT INTO notes (id, fields) VALUES (?, ?)", i, f.String()); err != nil {
			t.Fatal(err)
		}
		for k, v := range f {
			items := []string{v.str}
			if v.isList {
				items = v.items
			}
			for _, item := range items {
				if _, err := db.Exec("INSERT INTO fv VALUES (?, ?, ?)", i, k, item); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	for range 300 {
		var conds []Condition
		for range 1 + r.Intn(3) {
			conds = append(conds, Condition{Key: keys[r.Intn(3)], Op: Op(r.Intn(3)), Value: values[r.Intn(3)]})
			if conds[len(conds)-1].Op == OpHas {
				conds[len(conds)-1].Value = ""
			}
		}

		where, args := SQL(conds, "fv", "note_id", "notes.id")
		rows, err := db.Query("SELECT id FROM notes WHERE "+where+" ORDER BY id", args...)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int]bool{}
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			got[id] = true
		}
		rows.Close()

		for i, f := range notes {
			want := true
			for _, c := range conds {
				want = want && c.Match(f)
			}
			if got[i] != want {
				t.Fatalf("%v on note %d %s: SQL %v, Match %v", conds, i, f, got[i], want)
			}
		}
	}
}

func TestSQLNoConditions(t *testing.T) {
	where, args := SQL(nil, "fv", "note_id", "notes.id")
	if where != "1" || len(args) != 0 {
		t.Errorf("got %q %v", where, args)
	}
}

func TestPatchFlags(t *testing.T) {
	p, err := PatchFlags{
		Set:    []string{"status=ready", "url=a=b"},
		Unset:  []string{"owner"},
		Add:    []string{"tags=x", "tags=y"},
		Remove: []string{"tags=z"},
	}.Patch()
	if err != nil {
		t.Fatal(err)
	}

	got := Apply(Fields{"owner": String("me"), "tags": List("z", "w")}, p)
	want := Fields{"status": String("ready"), "url": String("a=b"), "tags": List("w", "x", "y")}
	if !got.Equal(want) {
		t.Errorf("got %s, want %s", got, want)
	}

	bad := []PatchFlags{
		{Set: []string{"a=1", "a=2"}},
		{Set: []string{"a=1"}, Unset: []string{"a"}},
		{Set: []string{"noequals"}},
		{Set: []string{"A=1"}},
		{Unset: []string{"A"}},
		{Add: []string{"tags"}},
		{Remove: []string{"=x"}},
		{Set: []string{fmt.Sprintf("a=%01025d", 0)}},
	}
	for _, pf := range bad {
		if _, err := pf.Patch(); err == nil {
			t.Errorf("%+v: want an error", pf)
		}
	}

	if !(PatchFlags{}).IsEmpty() || (PatchFlags{Unset: []string{"a"}}).IsEmpty() {
		t.Error("IsEmpty")
	}
}

func TestApplyStrict(t *testing.T) {
	f := Fields{"status": String("ready"), "tags": List("a")}

	cases := []struct {
		flags PatchFlags
		want  Fields
		err   bool
	}{
		{PatchFlags{Add: []string{"tags=b"}}, Fields{"status": String("ready"), "tags": List("a", "b")}, false},
		{PatchFlags{Add: []string{"new=b"}}, Fields{"status": String("ready"), "tags": List("a"), "new": List("b")}, false},
		{PatchFlags{Remove: []string{"tags=a"}}, Fields{"status": String("ready")}, false},
		{PatchFlags{Remove: []string{"missing=a"}}, f, false},
		// adding to or removing from a string is refused
		{PatchFlags{Add: []string{"status=x"}}, nil, true},
		{PatchFlags{Remove: []string{"status=ready"}}, nil, true},
		// unless the same change replaces it
		{PatchFlags{Unset: []string{"status"}, Add: []string{"status=x"}}, Fields{"status": List("x"), "tags": List("a")}, false},
		{PatchFlags{Set: []string{"tags=one"}}, Fields{"status": String("ready"), "tags": String("one")}, false},
	}
	for _, tc := range cases {
		p, err := tc.flags.Patch()
		if err != nil {
			t.Fatal(err)
		}

		got, err := ApplyStrict(f, p)
		if (err != nil) != tc.err {
			t.Errorf("%+v: err %v, want error %v", tc.flags, err, tc.err)
			continue
		}
		if !tc.err && !got.Equal(tc.want) {
			t.Errorf("%+v: got %s, want %s", tc.flags, got, tc.want)
		}
	}

	// too many keys
	many := Fields{}
	for i := range MaxKeys {
		many[fmt.Sprintf("k%d", i)] = String("v")
	}
	p, _ := PatchFlags{Set: []string{"one=more"}}.Patch()
	if _, err := ApplyStrict(many, p); err == nil {
		t.Error("want an error past MaxKeys")
	}
	if len(many) != MaxKeys {
		t.Error("ApplyStrict changed its input")
	}
}
