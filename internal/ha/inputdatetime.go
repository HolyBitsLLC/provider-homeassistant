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

const inputDatetimeDomain = "input_datetime"

// InputDatetimeEntry is an item of the Home Assistant input_datetime storage
// collection.
type InputDatetimeEntry struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	HasDate bool    `json:"has_date"`
	HasTime bool    `json:"has_time"`
	Icon    *string `json:"icon"`
	Initial *string `json:"initial"`
}

// InputDatetimeFields are the writable fields of an input_datetime helper.
type InputDatetimeFields struct {
	Name    string
	HasDate *bool
	HasTime *bool
	Icon    *string
	Initial *string
}

func inputDatetimeParams(f InputDatetimeFields) map[string]any {
	params := map[string]any{"name": f.Name}
	if f.HasDate != nil {
		params["has_date"] = *f.HasDate
	}
	if f.HasTime != nil {
		params["has_time"] = *f.HasTime
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	if f.Initial != nil {
		params["initial"] = *f.Initial
	}
	return params
}

// ListInputDatetimes returns every input_datetime helper.
func (c *Client) ListInputDatetimes(ctx context.Context) ([]InputDatetimeEntry, error) {
	var entries []InputDatetimeEntry
	if err := c.storageList(ctx, inputDatetimeDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateInputDatetime creates an input_datetime helper and returns it
// including its generated id.
func (c *Client) CreateInputDatetime(ctx context.Context, f InputDatetimeFields) (*InputDatetimeEntry, error) {
	var entry InputDatetimeEntry
	if err := c.storageCreate(ctx, inputDatetimeDomain, inputDatetimeParams(f), &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(inputDatetimeDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateInputDatetime updates the input_datetime helper with id and returns
// the stored item. Nil optional fields are omitted and reset to Home
// Assistant defaults.
func (c *Client) UpdateInputDatetime(ctx context.Context, id string, f InputDatetimeFields) (*InputDatetimeEntry, error) {
	var entry InputDatetimeEntry
	if err := c.storageUpdate(ctx, inputDatetimeDomain, id, inputDatetimeParams(f), &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteInputDatetime deletes the input_datetime helper with id. A missing
// helper is not an error.
func (c *Client) DeleteInputDatetime(ctx context.Context, id string) error {
	return storageDelete(c, ctx, inputDatetimeDomain, id, c.ListInputDatetimes, func(e InputDatetimeEntry) string { return e.ID })
}
