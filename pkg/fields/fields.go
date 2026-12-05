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

// Package fields implements note fields: a map from a key to a string or a
// list of strings. The CLI and the server store fields as a JSON object next
// to the note body, and sync them with the note.
package fields

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
)

// Limits on the fields of one note.
const (
	MaxKeys     = 64
	MaxKeyLen   = 64
	MaxValueLen = 1024
	MaxItems    = 256
)

var keyRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Value is the value of a field: a string or a list of strings.
type Value struct {
	str    string
	items  []string
	isList bool
}

// String returns a string value.
func String(s string) Value {
	return Value{str: s}
}

// List returns a list value with the given items, without duplicates.
func List(items ...string) Value {
	ret := Value{isList: true}
	for _, item := range items {
		if !slices.Contains(ret.items, item) {
			ret.items = append(ret.items, item)
		}
	}

	return ret
}

// IsList reports whether v is a list.
func (v Value) IsList() bool { return v.isList }

// Str returns the string of a string value.
func (v Value) Str() string { return v.str }

// Items returns a copy of the items of a list value.
func (v Value) Items() []string { return slices.Clone(v.items) }

// Equal reports whether v and o are the same value. Lists are equal if they
// have the same items in the same order.
func (v Value) Equal(o Value) bool {
	if v.isList != o.isList {
		return false
	}
	if v.isList {
		return slices.Equal(v.items, o.items)
	}

	return v.str == o.str
}

// MarshalJSON encodes a string value as a JSON string and a list value as an
// array of strings.
func (v Value) MarshalJSON() ([]byte, error) {
	if v.isList {
		items := v.items
		if items == nil {
			items = []string{}
		}

		return marshal(items)
	}

	return marshal(v.str)
}

// DecodeError is an error for JSON that is not a valid field value.
type DecodeError struct {
	err error
}

func (e DecodeError) Error() string {
	return fmt.Sprintf("a field value must be a string or a list of strings: %v", e.err)
}

func (e DecodeError) Unwrap() error { return e.err }

// Public returns the message to show to API users.
func (e DecodeError) Public() string { return e.Error() }

// UnmarshalJSON decodes a JSON string or an array of strings.
func (v *Value) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var items []string
		if err := json.Unmarshal(b, &items); err != nil {
			return DecodeError{err}
		}

		*v = List(items...)
		return nil
	}

	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return DecodeError{err}
	}

	*v = String(s)
	return nil
}

// marshal encodes v as JSON without escaping HTML characters.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}

	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Fields are the fields of a note, by key.
type Fields map[string]Value

// Parse decodes fields stored as a JSON object. An empty string is no fields.
func Parse(s string) (Fields, error) {
	ret := Fields{}
	if s == "" {
		return ret, nil
	}

	if err := json.Unmarshal([]byte(s), &ret); err != nil {
		return nil, fmt.Errorf("decoding fields: %w", err)
	}
	if ret == nil {
		ret = Fields{}
	}

	return ret, nil
}

// String encodes f as a JSON object with sorted keys, so that equal fields
// always give the same text. No fields give "{}".
func (f Fields) String() string {
	if len(f) == 0 {
		return "{}"
	}

	b, err := marshal(map[string]Value(f))
	if err != nil {
		// Values only hold strings, so encoding cannot fail.
		panic(fmt.Errorf("encoding fields: %w", err))
	}

	return string(b)
}

// MarshalJSON encodes f as a JSON object, "{}" when empty.
func (f Fields) MarshalJSON() ([]byte, error) {
	return []byte(f.String()), nil
}

// Clone returns a copy of f.
func (f Fields) Clone() Fields {
	ret := Fields{}
	for k, v := range f {
		if v.isList {
			v.items = slices.Clone(v.items)
		}
		ret[k] = v
	}

	return ret
}

// Equal reports whether f and o have the same keys with equal values.
func (f Fields) Equal(o Fields) bool {
	if len(f) != len(o) {
		return false
	}
	for k, v := range f {
		ov, ok := o[k]
		if !ok || !v.Equal(ov) {
			return false
		}
	}

	return true
}

// Keys returns the keys of f, sorted.
func (f Fields) Keys() []string {
	ret := make([]string, 0, len(f))
	for k := range f {
		ret = append(ret, k)
	}
	sort.Strings(ret)

	return ret
}

// ValidateKey checks that key is a valid field key.
func ValidateKey(key string) error {
	if len(key) > MaxKeyLen {
		return fmt.Errorf("field key %q is longer than %d characters", key, MaxKeyLen)
	}
	if !keyRe.MatchString(key) {
		return fmt.Errorf("invalid field key %q: use lowercase letters, digits, '_' and '-', starting with a letter", key)
	}

	return nil
}

// ValidateItem checks that s can be a string value or a list item.
func ValidateItem(key, s string) error {
	if len(s) > MaxValueLen {
		return fmt.Errorf("value of field %q is longer than %d bytes", key, MaxValueLen)
	}

	return nil
}

// Validate checks f against the key format and the limits.
func (f Fields) Validate() error {
	if len(f) > MaxKeys {
		return fmt.Errorf("a note can have at most %d fields, got %d", MaxKeys, len(f))
	}

	for _, k := range f.Keys() {
		if err := ValidateKey(k); err != nil {
			return err
		}

		v := f[k]
		if !v.isList {
			if err := ValidateItem(k, v.str); err != nil {
				return err
			}
			continue
		}

		if len(v.items) == 0 {
			return fmt.Errorf("field %q is an empty list", k)
		}
		if len(v.items) > MaxItems {
			return fmt.Errorf("field %q has more than %d items", k, MaxItems)
		}
		for _, item := range v.items {
			if err := ValidateItem(k, item); err != nil {
				return err
			}
		}
	}

	return nil
}
