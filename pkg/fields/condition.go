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
	"fmt"
	"slices"
	"strings"
)

// Op is the comparison of a Condition.
type Op int

const (
	// OpEq matches a key with the value, or a list containing it.
	OpEq Op = iota
	// OpNe matches a missing key, or a key without the value.
	OpNe
	// OpHas matches a key with any value.
	OpHas
)

// Condition is a filter on the fields of a note, such as status=ready,
// status!=done or branch (has the key).
type Condition struct {
	Key   string
	Op    Op
	Value string
}

// ParseCondition parses "key=value", "key!=value" or "key".
func ParseCondition(s string) (Condition, error) {
	var c Condition

	if i := strings.Index(s, "!="); i >= 0 {
		c = Condition{Key: s[:i], Op: OpNe, Value: s[i+2:]}
	} else if i := strings.Index(s, "="); i >= 0 {
		c = Condition{Key: s[:i], Op: OpEq, Value: s[i+1:]}
	} else {
		c = Condition{Key: s, Op: OpHas}
	}

	if err := ValidateKey(c.Key); err != nil {
		return Condition{}, fmt.Errorf("invalid condition %q: %w", s, err)
	}

	return c, nil
}

// ParseConditions parses conditions with ParseCondition.
func ParseConditions(ss []string) ([]Condition, error) {
	var ret []Condition
	for _, s := range ss {
		c, err := ParseCondition(s)
		if err != nil {
			return nil, err
		}
		ret = append(ret, c)
	}

	return ret, nil
}

// String returns the condition as it is written.
func (c Condition) String() string {
	switch c.Op {
	case OpNe:
		return c.Key + "!=" + c.Value
	case OpHas:
		return c.Key
	default:
		return c.Key + "=" + c.Value
	}
}

// Match reports whether f matches the condition.
func (c Condition) Match(f Fields) bool {
	v, ok := f[c.Key]
	has := ok && (v.str == c.Value && !v.isList || v.isList && slices.Contains(v.items, c.Value))

	switch c.Op {
	case OpHas:
		return ok
	case OpNe:
		return !has
	default:
		return has
	}
}

// SQL returns an SQL expression, with its arguments, that is true for the
// notes matching all the conditions. table is the table indexing field
// values (note_field_values), idColumn its column referring to the note, and
// noteID the expression for the note's id in the outer query. No conditions
// give "1".
func SQL(conds []Condition, table, idColumn, noteID string) (string, []any) {
	if len(conds) == 0 {
		return "1", nil
	}

	var parts []string
	var args []any
	for _, c := range conds {
		sub := fmt.Sprintf("SELECT 1 FROM %s fv WHERE fv.%s = %s AND fv.key = ?", table, idColumn, noteID)
		args = append(args, c.Key)

		switch c.Op {
		case OpHas:
			parts = append(parts, "EXISTS ("+sub+")")
		case OpNe:
			parts = append(parts, "NOT EXISTS ("+sub+" AND fv.value = ?)")
			args = append(args, c.Value)
		default:
			parts = append(parts, "EXISTS ("+sub+" AND fv.value = ?)")
			args = append(args, c.Value)
		}
	}

	return "(" + strings.Join(parts, " AND ") + ")", args
}

// ParseAssignment parses "key=value", as given to --set, --add and --remove.
func ParseAssignment(s string) (string, string, error) {
	i := strings.Index(s, "=")
	if i < 0 {
		return "", "", fmt.Errorf("%q should be key=value", s)
	}

	key, value := s[:i], s[i+1:]
	if err := ValidateKey(key); err != nil {
		return "", "", err
	}
	if err := ValidateItem(key, value); err != nil {
		return "", "", err
	}

	return key, value, nil
}

// PatchFlags are the field flags of a command, as given.
type PatchFlags struct {
	Set    []string
	Unset  []string
	Add    []string
	Remove []string
}

// IsEmpty reports whether no field flag was given.
func (p PatchFlags) IsEmpty() bool {
	return len(p.Set) == 0 && len(p.Unset) == 0 && len(p.Add) == 0 && len(p.Remove) == 0
}

// Patch parses the flags into a patch. A key can't be both set and unset,
// and can be set only once.
func (p PatchFlags) Patch() (Patch, error) {
	var ret Patch

	for _, s := range p.Set {
		k, v, err := ParseAssignment(s)
		if err != nil {
			return Patch{}, fmt.Errorf("--set: %w", err)
		}
		if _, ok := ret.Set[k]; ok {
			return Patch{}, fmt.Errorf("--set: %s is given more than once", k)
		}
		if ret.Set == nil {
			ret.Set = map[string]*Value{}
		}
		val := String(v)
		ret.Set[k] = &val
	}

	for _, k := range p.Unset {
		if err := ValidateKey(k); err != nil {
			return Patch{}, fmt.Errorf("--unset: %w", err)
		}
		if _, ok := ret.Set[k]; ok {
			return Patch{}, fmt.Errorf("%s is both set and unset", k)
		}
		if ret.Set == nil {
			ret.Set = map[string]*Value{}
		}
		ret.Set[k] = nil
	}

	for _, s := range p.Add {
		k, v, err := ParseAssignment(s)
		if err != nil {
			return Patch{}, fmt.Errorf("--add: %w", err)
		}
		if ret.Add == nil {
			ret.Add = map[string][]string{}
		}
		ret.Add[k] = append(ret.Add[k], v)
	}

	for _, s := range p.Remove {
		k, v, err := ParseAssignment(s)
		if err != nil {
			return Patch{}, fmt.Errorf("--remove: %w", err)
		}
		if ret.Remove == nil {
			ret.Remove = map[string][]string{}
		}
		ret.Remove[k] = append(ret.Remove[k], v)
	}

	return ret, nil
}

// ApplyStrict applies p to f like Apply, but refuses to add to or remove
// from a key that holds a string, which Apply would turn into a list. Use it
// for changes a person or agent asks for, and Apply for sync.
func ApplyStrict(f Fields, p Patch) (Fields, error) {
	afterSet := Apply(f, Patch{Set: p.Set})

	for _, m := range []map[string][]string{p.Add, p.Remove} {
		for _, k := range sortedKeys(m) {
			if v, ok := afterSet[k]; ok && !v.isList {
				return nil, fmt.Errorf("%s holds a string, not a list: use --set to replace it", k)
			}
		}
	}

	ret := Apply(f, p)
	if err := ret.Validate(); err != nil {
		return nil, err
	}

	return ret, nil
}
