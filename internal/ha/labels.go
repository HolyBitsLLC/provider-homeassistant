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

// AddLabel returns labels with labelID appended when not already present. The
// input slice is not modified and the order of existing labels is preserved.
func AddLabel(labels []string, labelID string) []string {
	out := make([]string, 0, len(labels)+1)
	out = append(out, labels...)
	for _, l := range out {
		if l == labelID {
			return out
		}
	}
	return append(out, labelID)
}

// RemoveLabel returns labels with every occurrence of labelID removed. The
// input slice is not modified and the relative order of other labels is
// preserved. Missing labels yield a copy of the input.
func RemoveLabel(labels []string, labelID string) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if l == labelID {
			continue
		}
		out = append(out, l)
	}
	return out
}
