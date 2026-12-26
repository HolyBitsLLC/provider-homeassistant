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

import "context"

const inputBooleanDomain = "input_boolean"

// InputBooleanEntry is an item of the Home Assistant input_boolean storage
// collection.
type InputBooleanEntry struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Initial *bool   `json:"initial"`
	Icon    *string `json:"icon"`
}

// InputBooleanFields are the writable fields of an input_boolean helper.
// Nil optional fields are omitted (Home Assistant clears them on update and
// applies its default false / unset icon).
type InputBooleanFields struct {
	Name    string
	Initial *bool
	Icon    *string
}

// ListInputBooleans returns every input_boolean helper.
func (c *Client) ListInputBooleans(ctx context.Context) ([]InputBooleanEntry, error) {
	var entries []InputBooleanEntry
	if err := c.storageList(ctx, inputBooleanDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateInputBoolean creates an input_boolean helper and returns it including
// its generated id.
func (c *Client) CreateInputBoolean(ctx context.Context, f InputBooleanFields) (*InputBooleanEntry, error) {
	params := map[string]any{"name": f.Name}
	if f.Initial != nil {
		params["initial"] = *f.Initial
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	var entry InputBooleanEntry
	if err := c.storageCreate(ctx, inputBooleanDomain, params, &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(inputBooleanDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateInputBoolean updates the input_boolean helper with id and returns the
// stored item. Nil optional fields are omitted and reset to Home Assistant
// defaults.
func (c *Client) UpdateInputBoolean(ctx context.Context, id string, f InputBooleanFields) (*InputBooleanEntry, error) {
	params := map[string]any{"name": f.Name}
	if f.Initial != nil {
		params["initial"] = *f.Initial
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	var entry InputBooleanEntry
	if err := c.storageUpdate(ctx, inputBooleanDomain, id, params, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteInputBoolean deletes the input_boolean helper with id. A missing
// helper is not an error.
func (c *Client) DeleteInputBoolean(ctx context.Context, id string) error {
	return storageDelete(c, ctx, inputBooleanDomain, id, c.ListInputBooleans, func(e InputBooleanEntry) string { return e.ID })
}
