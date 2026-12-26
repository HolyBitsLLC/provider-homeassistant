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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// Home Assistant YAML-backed config API components.
const (
	ConfigComponentAutomation = "automation"
	ConfigComponentScript     = "script"
	ConfigComponentScene      = "scene"
)

// ConfigItemPath returns the REST path for a YAML-backed config entry.
func configItemPath(component, configKey string) string {
	return "config/" + component + "/config/" + url.PathEscape(configKey)
}

// GetConfigItem reads one automation, script, or scene configuration over REST.
// found is false when Home Assistant responds with HTTP 404. The returned raw
// JSON is the stored configuration object.
func (c *Client) GetConfigItem(ctx context.Context, component, configKey string) (raw json.RawMessage, found bool, err error) {
	if configKey == "" {
		return nil, false, fmt.Errorf("cannot get %s config: config key is empty", component)
	}
	if err := c.doREST(ctx, http.MethodGet, configItemPath(component, configKey), nil, nil, &raw); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("cannot get Home Assistant %s config %q: %w", component, configKey, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil, false, nil
	}
	return raw, true, nil
}

// SaveConfigItem creates or replaces one automation, script, or scene
// configuration over REST. Home Assistant validates the configuration and
// writes it to its YAML-backed store.
func (c *Client) SaveConfigItem(ctx context.Context, component, configKey string, config json.RawMessage) error {
	if configKey == "" {
		return fmt.Errorf("cannot save %s config: config key is empty", component)
	}
	if len(bytes.TrimSpace(config)) == 0 {
		return fmt.Errorf("cannot save %s config %q: config is empty", component, configKey)
	}
	if err := c.doREST(ctx, http.MethodPost, configItemPath(component, configKey), nil, config, nil); err != nil {
		return fmt.Errorf("cannot save Home Assistant %s config %q: %w", component, configKey, err)
	}
	return nil
}

// DeleteConfigItem deletes one automation, script, or scene configuration over
// REST. A missing configuration is not an error; Home Assistant reports a
// missing entry as HTTP 400 "Resource not found" on DELETE, so absence is
// confirmed with GET before returning an error.
func (c *Client) DeleteConfigItem(ctx context.Context, component, configKey string) error {
	if configKey == "" {
		return fmt.Errorf("cannot delete %s config: config key is empty", component)
	}
	err := c.doREST(ctx, http.MethodDelete, configItemPath(component, configKey), nil, nil, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	if _, found, getErr := c.GetConfigItem(ctx, component, configKey); getErr == nil && !found {
		return nil
	}
	return fmt.Errorf("cannot delete Home Assistant %s config %q: %w", component, configKey, err)
}

// DecodeJSONObject parses raw JSON that must be a JSON object. Errors never
// echo the configuration contents.
func DecodeJSONObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("JSON object is required")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, fmt.Errorf("JSON object is required: %w", err)
	}
	if obj == nil {
		return nil, fmt.Errorf("JSON object is required")
	}
	return obj, nil
}

// PrepareConfigItem validates that raw is a JSON object and, for automation and
// scene configurations, ensures the embedded "id" equals configKey. Home
// Assistant's automation and scene config endpoints overwrite the stored id
// with the posted body's "id" when present (and inject it when absent), so a
// conflicting id would corrupt the config_key -> id mapping.
func PrepareConfigItem(component, configKey string, raw json.RawMessage) (json.RawMessage, error) {
	obj, err := DecodeJSONObject(raw)
	if err != nil {
		return nil, fmt.Errorf("%s config must be a JSON object", component)
	}
	if component == ConfigComponentAutomation || component == ConfigComponentScene {
		if rawID, ok := obj["id"]; ok {
			var id string
			if err := json.Unmarshal(rawID, &id); err != nil || id != configKey {
				return nil, fmt.Errorf("%s config.id must be omitted or equal configId %q", component, configKey)
			}
		} else {
			encoded, err := json.Marshal(configKey)
			if err != nil {
				return nil, fmt.Errorf("cannot encode %s config id: %w", component, err)
			}
			obj["id"] = encoded
		}
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("cannot encode %s config: %w", component, err)
	}
	return out, nil
}

// NormalizeConfigJSON decodes a config object and applies Home Assistant's
// in-place validation rewrites for comparison:
//   - automation: top-level trigger/condition/action are renamed to
//     triggers/conditions/actions;
//   - automation and script: legacy action key "service" is renamed to
//     "action" (Home Assistant's config validation mutates posted actions in
//     place before writing the YAML store).
//
// If both old and new keys are present they are left untouched so invalid
// configurations still compare unequal.
func NormalizeConfigJSON(component string, raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%s config is empty", component)
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return nil, fmt.Errorf("cannot decode %s config for comparison: %w", component, err)
	}
	return normalizeConfigValue(component, value, true), nil
}

// ConfigJSONEqual compares a desired and an observed config semantically
// (ignoring JSON object key order) after applying Home Assistant's validation
// rewrites with NormalizeConfigJSON.
func ConfigJSONEqual(component string, desired, observed json.RawMessage) (bool, error) {
	normDesired, err := NormalizeConfigJSON(component, desired)
	if err != nil {
		return false, err
	}
	normObserved, err := NormalizeConfigJSON(component, observed)
	if err != nil {
		return false, err
	}
	return ValuesEqual(normDesired, normObserved), nil
}

func normalizeConfigValue(component string, value any, top bool) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			out[key] = normalizeConfigValue(component, child, false)
		}
		if component == ConfigComponentAutomation && top {
			renameJSONKey(out, "trigger", "triggers")
			renameJSONKey(out, "condition", "conditions")
			renameJSONKey(out, "action", "actions")
		}
		if component == ConfigComponentAutomation || component == ConfigComponentScript {
			renameJSONKey(out, "service", "action")
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = normalizeConfigValue(component, v[i], false)
		}
		return out
	default:
		return value
	}
}

func renameJSONKey(obj map[string]any, oldKey, newKey string) {
	value, hasOld := obj[oldKey]
	if !hasOld {
		return
	}
	if _, hasNew := obj[newKey]; hasNew {
		return
	}
	delete(obj, oldKey)
	obj[newKey] = value
}
