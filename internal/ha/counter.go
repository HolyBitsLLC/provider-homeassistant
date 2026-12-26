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

const counterDomain = "counter"

// CounterEntry is an item of the Home Assistant counter storage collection.
// Initial, Restore, and Step include Home Assistant defaults (0, true, 1).
type CounterEntry struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Icon    *string `json:"icon"`
	Initial int64   `json:"initial"`
	Maximum *int64  `json:"maximum"`
	Minimum *int64  `json:"minimum"`
	Restore bool    `json:"restore"`
	Step    int64   `json:"step"`
}

// CounterFields are the writable fields of a counter helper. Maximum and
// Minimum are nullable in Home Assistant and are always sent (null clears).
// Nil Initial, Restore, and Step are omitted so Home Assistant applies its
// defaults.
type CounterFields struct {
	Name    string
	Icon    *string
	Initial *int64
	Maximum *int64
	Minimum *int64
	Restore *bool
	Step    *int64
}

func counterParams(f CounterFields) map[string]any {
	params := map[string]any{
		"name":    f.Name,
		"maximum": nil,
		"minimum": nil,
	}
	if f.Maximum != nil {
		params["maximum"] = *f.Maximum
	}
	if f.Minimum != nil {
		params["minimum"] = *f.Minimum
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	if f.Initial != nil {
		params["initial"] = *f.Initial
	}
	if f.Restore != nil {
		params["restore"] = *f.Restore
	}
	if f.Step != nil {
		params["step"] = *f.Step
	}
	return params
}

// ListCounters returns every counter helper.
func (c *Client) ListCounters(ctx context.Context) ([]CounterEntry, error) {
	var entries []CounterEntry
	if err := c.storageList(ctx, counterDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateCounter creates a counter helper and returns it including its
// generated id.
func (c *Client) CreateCounter(ctx context.Context, f CounterFields) (*CounterEntry, error) {
	var entry CounterEntry
	if err := c.storageCreate(ctx, counterDomain, counterParams(f), &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(counterDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateCounter updates the counter helper with id and returns the stored
// item. Nil Maximum/Minimum clear the bounds; nil Initial/Restore/Step reset
// to Home Assistant defaults.
func (c *Client) UpdateCounter(ctx context.Context, id string, f CounterFields) (*CounterEntry, error) {
	var entry CounterEntry
	if err := c.storageUpdate(ctx, counterDomain, id, counterParams(f), &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteCounter deletes the counter helper with id. A missing helper is not an
// error.
func (c *Client) DeleteCounter(ctx context.Context, id string) error {
	return storageDelete(c, ctx, counterDomain, id, c.ListCounters, func(e CounterEntry) string { return e.ID })
}
