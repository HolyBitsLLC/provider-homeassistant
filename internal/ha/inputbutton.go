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

const inputButtonDomain = "input_button"

// InputButtonEntry is an item of the Home Assistant input_button storage
// collection.
type InputButtonEntry struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Icon *string `json:"icon"`
}

// InputButtonFields are the writable fields of an input_button helper.
type InputButtonFields struct {
	Name string
	Icon *string
}

// ListInputButtons returns every input_button helper.
func (c *Client) ListInputButtons(ctx context.Context) ([]InputButtonEntry, error) {
	var entries []InputButtonEntry
	if err := c.storageList(ctx, inputButtonDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateInputButton creates an input_button helper and returns it including
// its generated id.
func (c *Client) CreateInputButton(ctx context.Context, f InputButtonFields) (*InputButtonEntry, error) {
	params := map[string]any{"name": f.Name}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	var entry InputButtonEntry
	if err := c.storageCreate(ctx, inputButtonDomain, params, &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(inputButtonDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateInputButton updates the input_button helper with id and returns the
// stored item. A nil icon clears it.
func (c *Client) UpdateInputButton(ctx context.Context, id string, f InputButtonFields) (*InputButtonEntry, error) {
	params := map[string]any{"name": f.Name}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	var entry InputButtonEntry
	if err := c.storageUpdate(ctx, inputButtonDomain, id, params, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteInputButton deletes the input_button helper with id. A missing helper
// is not an error.
func (c *Client) DeleteInputButton(ctx context.Context, id string) error {
	return storageDelete(c, ctx, inputButtonDomain, id, c.ListInputButtons, func(e InputButtonEntry) string { return e.ID })
}
