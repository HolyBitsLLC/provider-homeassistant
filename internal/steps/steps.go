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

// Package steps decodes and merges flow step inputs for the Integration and
// IntegrationOptions controllers.
package steps

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

// Decode converts spec.forProvider.steps into step_id -> form fields. A null
// or empty raw step is treated as an empty object. Errors name the step but
// never include its values.
func Decode(raw map[string]apiextensionsv1.JSON) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(raw))
	for stepID, step := range raw {
		if len(step.Raw) == 0 || string(step.Raw) == "null" {
			out[stepID] = map[string]any{}
			continue
		}
		var fields map[string]any
		if err := json.Unmarshal(step.Raw, &fields); err != nil {
			return nil, fmt.Errorf("steps[%q] must be a JSON object of form fields", stepID)
		}
		if fields == nil {
			fields = map[string]any{}
		}
		out[stepID] = fields
	}
	return out, nil
}

// DecodeSensitive parses the Secret payload: a JSON object mapping step_id to
// an object of form fields. Errors are intentionally generic so secret
// contents are never echoed.
func DecodeSensitive(data []byte) (map[string]map[string]any, error) {
	if len(data) == 0 {
		return map[string]map[string]any{}, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("sensitiveSteps Secret value must be a JSON object mapping step_id to form fields")
	}
	out := make(map[string]map[string]any, len(raw))
	for stepID, rawFields := range raw {
		if len(rawFields) == 0 || string(rawFields) == "null" {
			out[stepID] = map[string]any{}
			continue
		}
		var fields map[string]any
		if err := json.Unmarshal(rawFields, &fields); err != nil {
			return nil, fmt.Errorf("sensitiveSteps Secret entry %q must be a JSON object of form fields", stepID)
		}
		if fields == nil {
			fields = map[string]any{}
		}
		out[stepID] = fields
	}
	return out, nil
}

// Merge returns base with sensitive overlaid. Sensitive fields win; nested
// objects are merged recursively. Inputs are not modified.
func Merge(base, sensitive map[string]map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(base)+len(sensitive))
	for stepID, fields := range base {
		out[stepID] = cloneMap(fields)
	}
	for stepID, fields := range sensitive {
		if existing, ok := out[stepID]; ok {
			out[stepID] = mergeMaps(existing, fields)
			continue
		}
		out[stepID] = cloneMap(fields)
	}
	return out
}

func mergeMaps(base, overlay map[string]any) map[string]any {
	out := cloneMap(base)
	for k, v := range overlay {
		if vm, ok := v.(map[string]any); ok {
			if bm, ok := out[k].(map[string]any); ok {
				out[k] = mergeMaps(bm, vm)
				continue
			}
		}
		out[k] = cloneValue(v)
	}
	return out
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return cloneMap(t)
	case []any:
		cp := make([]any, len(t))
		for i := range t {
			cp[i] = cloneValue(t[i])
		}
		return cp
	default:
		return v
	}
}

// canonical returns the canonical JSON encoding of raw steps (keys sorted,
// values normalized through JSON). It never includes Secret values.
func canonical(raw map[string]apiextensionsv1.JSON) string {
	norm := make(map[string]any, len(raw))
	for stepID, step := range raw {
		if len(step.Raw) == 0 || string(step.Raw) == "null" {
			norm[stepID] = map[string]any{}
			continue
		}
		var v any
		if err := json.Unmarshal(step.Raw, &v); err != nil {
			norm[stepID] = string(step.Raw)
			continue
		}
		norm[stepID] = v
	}
	b, err := json.Marshal(norm)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Hash returns a sha256 digest of spec.forProvider.steps (public values only).
func Hash(raw map[string]apiextensionsv1.JSON) string {
	sum := sha256.Sum256([]byte(canonical(raw)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Digest returns a digest of spec.forProvider.steps plus an opaque descriptor
// of the referenced sensitive Secret (name/key/resourceVersion, never its
// contents). It is used by IntegrationOptions to detect desired changes.
// An empty secretDescriptor means no sensitive Secret is referenced.
func Digest(raw map[string]apiextensionsv1.JSON, secretDescriptor string) string {
	h := sha256.New()
	h.Write([]byte(canonical(raw)))
	h.Write([]byte{0})
	h.Write([]byte(secretDescriptor))
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// CopyMap returns a shallow copy of m (used when passing params to tests).
func CopyMap(m map[string]any) map[string]any {
	return maps.Clone(m)
}
