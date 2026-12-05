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
	"sort"
)

// Patch is a change to the fields of a note. Set replaces values, and a nil
// value removes the key. Add adds items to lists and Remove removes items
// from lists. Set is applied first, then Add, then Remove.
type Patch struct {
	Set    map[string]*Value   `json:"fields,omitempty"`
	Add    map[string][]string `json:"add,omitempty"`
	Remove map[string][]string `json:"remove,omitempty"`
}

// IsEmpty reports whether p changes nothing.
func (p Patch) IsEmpty() bool {
	return len(p.Set) == 0 && len(p.Add) == 0 && len(p.Remove) == 0
}

// Validate checks the keys and values in p.
func (p Patch) Validate() error {
	for k, v := range p.Set {
		if err := ValidateKey(k); err != nil {
			return err
		}
		if v == nil {
			continue
		}
		if err := (Fields{k: *v}).Validate(); err != nil {
			return err
		}
	}

	for _, m := range []map[string][]string{p.Add, p.Remove} {
		for k, items := range m {
			if err := ValidateKey(k); err != nil {
				return err
			}
			if len(items) > MaxItems {
				return fmt.Errorf("field %q has more than %d items", k, MaxItems)
			}
			for _, item := range items {
				if err := ValidateItem(k, item); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// Apply returns f with p applied. f is not changed.
//
// Apply never fails, so that sync can always apply a patch made against an
// older copy of the fields. Adding to a key that holds a string makes a list
// of the string and the new items. Removing from a string removes the key if
// the string is one of the items. A list left with no items is removed.
func Apply(f Fields, p Patch) Fields {
	ret := f.Clone()

	for _, k := range sortedKeys(p.Set) {
		if v := p.Set[k]; v == nil {
			delete(ret, k)
		} else {
			ret[k] = Fields{k: *v}.Clone()[k]
		}
	}

	for _, k := range sortedKeys(p.Add) {
		items := p.Add[k]
		if len(items) == 0 {
			continue
		}

		cur, ok := ret[k]
		switch {
		case !ok:
			ret[k] = List(items...)
		case cur.isList:
			ret[k] = List(append(cur.Items(), items...)...)
		default:
			ret[k] = List(append([]string{cur.str}, items...)...)
		}
	}

	for _, k := range sortedKeys(p.Remove) {
		items := p.Remove[k]
		cur, ok := ret[k]
		if !ok || len(items) == 0 {
			continue
		}

		if !cur.isList {
			if slices.Contains(items, cur.str) {
				delete(ret, k)
			}
			continue
		}

		var kept []string
		for _, item := range cur.items {
			if !slices.Contains(items, item) {
				kept = append(kept, item)
			}
		}
		if len(kept) == 0 {
			delete(ret, k)
		} else {
			ret[k] = List(kept...)
		}
	}

	return ret
}

// Diff returns the patch that turns base into cur, so that
// Apply(base, Diff(base, cur)) equals cur. A list changed only by adding or
// removing items gives Add and Remove, so that a server applying the patch
// keeps items that others added in the meantime. Any other change gives Set.
func Diff(base, cur Fields) Patch {
	var p Patch

	keys := map[string]bool{}
	for k := range base {
		keys[k] = true
	}
	for k := range cur {
		keys[k] = true
	}

	for _, k := range sortedKeys(keys) {
		b, inBase := base[k]
		c, inCur := cur[k]

		switch {
		case !inCur:
			setKey(&p, k, nil)
		case !inBase:
			v := c
			setKey(&p, k, &v)
		case b.Equal(c):
			continue
		case b.isList && c.isList:
			added := minus(c.items, b.items)
			removed := minus(b.items, c.items)

			got := Apply(Fields{k: b}, Patch{Add: map[string][]string{k: added}, Remove: map[string][]string{k: removed}})[k]
			if !got.Equal(c) {
				// Only the order changed, or Apply would order the items
				// differently: send the whole list.
				v := c
				setKey(&p, k, &v)
				continue
			}

			if len(added) > 0 {
				if p.Add == nil {
					p.Add = map[string][]string{}
				}
				p.Add[k] = added
			}
			if len(removed) > 0 {
				if p.Remove == nil {
					p.Remove = map[string][]string{}
				}
				p.Remove[k] = removed
			}
		default:
			v := c
			setKey(&p, k, &v)
		}
	}

	return p
}

func setKey(p *Patch, k string, v *Value) {
	if p.Set == nil {
		p.Set = map[string]*Value{}
	}
	p.Set[k] = v
}

// minus returns the items of a that are not in b, in the order of a.
func minus(a, b []string) []string {
	var ret []string
	for _, item := range a {
		if !slices.Contains(b, item) {
			ret = append(ret, item)
		}
	}

	return ret
}

func sortedKeys[V any](m map[string]V) []string {
	ret := make([]string, 0, len(m))
	for k := range m {
		ret = append(ret, k)
	}
	sort.Strings(ret)

	return ret
}
