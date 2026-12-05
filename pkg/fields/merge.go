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
	"strings"
)

// Conflict is a key that both sides changed to different values. Merge keeps
// the server's value. A nil value means the side removed the key.
type Conflict struct {
	Key    string
	Local  *Value
	Server *Value
}

// Merge does a three-way merge of the fields of a note, key by key. base is
// the fields as of the last sync, local the fields on this device, and server
// the fields on the server.
//
//   - A key that only one side changed takes that side's value.
//   - A key that both sides changed to the same value takes that value.
//   - A list that both sides changed keeps the items either side added and
//     drops the items either side removed.
//   - Any other key that both sides changed takes the server's value, and is
//     returned as a conflict so that the local value is not lost silently.
func Merge(base, local, server Fields) (Fields, []Conflict) {
	ret := Fields{}
	var conflicts []Conflict

	keys := map[string]bool{}
	for _, f := range []Fields{base, local, server} {
		for k := range f {
			keys[k] = true
		}
	}

	for _, k := range sortedKeys(keys) {
		b := lookup(base, k)
		l := lookup(local, k)
		s := lookup(server, k)

		var res *Value
		switch {
		case equal(l, b):
			res = s
		case equal(s, b):
			res = l
		case equal(l, s):
			res = l
		case l != nil && s != nil && l.isList && s.isList && (b == nil || b.isList):
			var baseItems []string
			if b != nil {
				baseItems = b.items
			}

			v := Apply(Fields{k: *s}, Patch{
				Add:    map[string][]string{k: minus(l.items, baseItems)},
				Remove: map[string][]string{k: minus(baseItems, l.items)},
			})[k]
			if len(v.items) > 0 {
				res = &v
			}
		default:
			res = s
			conflicts = append(conflicts, Conflict{Key: k, Local: l, Server: s})
		}

		if res != nil {
			ret[k] = *res
		}
	}

	return ret, conflicts
}

func lookup(f Fields, k string) *Value {
	v, ok := f[k]
	if !ok {
		return nil
	}

	return &v
}

func equal(a, b *Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}

	return a.Equal(*b)
}

// Format returns a short text form of a field, such as "status: done" or
// "tags: a, b". A nil value is shown as removed.
func Format(key string, v *Value) string {
	switch {
	case v == nil:
		return fmt.Sprintf("%s: (removed)", key)
	case v.isList:
		return fmt.Sprintf("%s: %s", key, strings.Join(v.items, ", "))
	default:
		return fmt.Sprintf("%s: %s", key, v.str)
	}
}
