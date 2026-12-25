/*
Copyright 2025 The HolyBitsLLC Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package ha

import (
	"encoding/json"
	"reflect"
	"sort"
)

// DecodeJSONValue decodes raw JSON using float64 for numbers, matching how
// desired values decoded from Kubernetes JSON behave. Empty input returns
// (nil, false).
func DecodeJSONValue(raw json.RawMessage) (any, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, false
	}
	if v == nil {
		return nil, false
	}
	return v, true
}

// ValuesEqual compares two JSON-shaped values by their canonical JSON
// encoding. JSON numbers decoded by encoding/json both become float64.
func ValuesEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ab, err := json.Marshal(a)
	if err != nil {
		return reflect.DeepEqual(a, b)
	}
	bb, err := json.Marshal(b)
	if err != nil {
		return reflect.DeepEqual(a, b)
	}
	return string(ab) == string(bb)
}

// SortedStrings returns a sorted copy of in.
func SortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// StringPtrEqual compares two optional strings.
func StringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// StringPtrValue dereferences p or returns fallback.
func StringPtrValue(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}

// StringSliceEqual reports whether two string slices contain the same
// elements, treating nil and empty slices as equal. Order matters for slices
// decoded from JSON arrays; callers that need set semantics sort first.
func StringSliceEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// StringSetEqual reports whether two string slices contain the same set of
// values, ignoring order, duplicates, and nil vs empty.
func StringSetEqual(a, b []string) bool {
	as := uniqueSorted(a)
	bs := uniqueSorted(b)
	return StringSliceEqual(as, bs)
}

func uniqueSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	cp := SortedStrings(in)
	out := cp[:0]
	for i, s := range cp {
		if i == 0 || s != cp[i-1] {
			out = append(out, s)
		}
	}
	return out
}
