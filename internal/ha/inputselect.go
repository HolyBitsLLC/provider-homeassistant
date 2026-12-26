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

const inputSelectDomain = "input_select"

// InputSelectEntry is an item of the Home Assistant input_select storage
// collection.
type InputSelectEntry struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Options []string `json:"options"`
	Initial *string  `json:"initial"`
	Icon    *string  `json:"icon"`
}

// InputSelectFields are the writable fields of an input_select helper.
type InputSelectFields struct {
	Name    string
	Options []string
	Initial *string
	Icon    *string
}

func inputSelectParams(f InputSelectFields) map[string]any {
	params := map[string]any{
		"name":    f.Name,
		"options": nonNilStrings(f.Options),
	}
	if f.Initial != nil {
		params["initial"] = *f.Initial
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	return params
}

// ListInputSelects returns every input_select helper.
func (c *Client) ListInputSelects(ctx context.Context) ([]InputSelectEntry, error) {
	var entries []InputSelectEntry
	if err := c.storageList(ctx, inputSelectDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateInputSelect creates an input_select helper and returns it including
// its generated id.
func (c *Client) CreateInputSelect(ctx context.Context, f InputSelectFields) (*InputSelectEntry, error) {
	var entry InputSelectEntry
	if err := c.storageCreate(ctx, inputSelectDomain, inputSelectParams(f), &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(inputSelectDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateInputSelect updates the input_select helper with id and returns the
// stored item. Nil optional fields are omitted and reset to Home Assistant
// defaults.
func (c *Client) UpdateInputSelect(ctx context.Context, id string, f InputSelectFields) (*InputSelectEntry, error) {
	var entry InputSelectEntry
	if err := c.storageUpdate(ctx, inputSelectDomain, id, inputSelectParams(f), &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteInputSelect deletes the input_select helper with id. A missing helper
// is not an error.
func (c *Client) DeleteInputSelect(ctx context.Context, id string) error {
	return storageDelete(c, ctx, inputSelectDomain, id, c.ListInputSelects, func(e InputSelectEntry) string { return e.ID })
}
