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

const timerDomain = "timer"

// TimerEntry is an item of the Home Assistant timer storage collection.
// Duration is stored by Home Assistant in "H:MM:SS" form (for example
// "0:05:00"); Restore defaults to false.
type TimerEntry struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Icon     *string `json:"icon"`
	Duration string  `json:"duration"`
	Restore  bool    `json:"restore"`
}

// TimerFields are the writable fields of a timer helper. Nil Duration and
// Restore are omitted so Home Assistant applies its defaults ("0:00:00" and
// false).
type TimerFields struct {
	Name     string
	Icon     *string
	Duration *string
	Restore  *bool
}

func timerParams(f TimerFields) map[string]any {
	params := map[string]any{"name": f.Name}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	if f.Duration != nil {
		params["duration"] = *f.Duration
	}
	if f.Restore != nil {
		params["restore"] = *f.Restore
	}
	return params
}

// ListTimers returns every timer helper.
func (c *Client) ListTimers(ctx context.Context) ([]TimerEntry, error) {
	var entries []TimerEntry
	if err := c.storageList(ctx, timerDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateTimer creates a timer helper and returns it including its generated
// id.
func (c *Client) CreateTimer(ctx context.Context, f TimerFields) (*TimerEntry, error) {
	var entry TimerEntry
	if err := c.storageCreate(ctx, timerDomain, timerParams(f), &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(timerDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateTimer updates the timer helper with id and returns the stored item.
// Nil optional fields are omitted and reset to Home Assistant defaults.
func (c *Client) UpdateTimer(ctx context.Context, id string, f TimerFields) (*TimerEntry, error) {
	var entry TimerEntry
	if err := c.storageUpdate(ctx, timerDomain, id, timerParams(f), &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteTimer deletes the timer helper with id. A missing helper is not an
// error.
func (c *Client) DeleteTimer(ctx context.Context, id string) error {
	return storageDelete(c, ctx, timerDomain, id, c.ListTimers, func(e TimerEntry) string { return e.ID })
}
