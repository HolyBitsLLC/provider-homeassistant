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
	"context"
	"errors"
	"fmt"
)

// PersonEntry is an entry of the Home Assistant person storage collection
// (person/list storage items, person/create, person/update). It never contains
// secrets.
type PersonEntry struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	UserID         *string  `json:"user_id"`
	DeviceTrackers []string `json:"device_trackers"`
	Picture        *string  `json:"picture,omitempty"`
}

// PersonList is the person/list response. Storage persons are editable through
// the WebSocket API; Config persons come from YAML configuration and are
// read-only.
type PersonList struct {
	Storage []PersonEntry `json:"storage"`
	Config  []PersonEntry `json:"config"`
}

// PersonFields are the writable managed fields of a person. UserID nil means
// no linked user; DeviceTrackers nil means an empty tracker list.
type PersonFields struct {
	Name           string
	UserID         *string
	DeviceTrackers []string
}

func personParams(fields PersonFields) map[string]any {
	params := map[string]any{
		"name":            fields.Name,
		"device_trackers": nonNilStrings(fields.DeviceTrackers),
	}
	// Preserve explicit JSON null so user_id can be cleared on update.
	if fields.UserID == nil {
		params["user_id"] = nil
	} else {
		params["user_id"] = *fields.UserID
	}
	return params
}

// ListPersons returns the editable storage persons and the YAML-configured
// persons from person/list.
func (c *Client) ListPersons(ctx context.Context) (*PersonList, error) {
	var result PersonList
	if err := c.WSCommand(ctx, "person/list", nil, &result); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant persons: %w", err)
	}
	if result.Storage == nil {
		result.Storage = []PersonEntry{}
	}
	if result.Config == nil {
		result.Config = []PersonEntry{}
	}
	return &result, nil
}

// CreatePerson creates a person via person/create. Home Assistant generates the
// person id from the name (slugified, suffixed on collision); the returned
// entry includes it.
func (c *Client) CreatePerson(ctx context.Context, fields PersonFields) (*PersonEntry, error) {
	var entry PersonEntry
	if err := c.WSCommand(ctx, "person/create", personParams(fields), &entry); err != nil {
		return nil, fmt.Errorf("cannot create Home Assistant person %q: %w", fields.Name, err)
	}
	if entry.ID == "" {
		return nil, fmt.Errorf("cannot create Home Assistant person %q: Home Assistant returned no person id", fields.Name)
	}
	return &entry, nil
}

// UpdatePerson updates the managed fields of a storage person via
// person/update. The person's picture (if any) is not sent and is preserved by
// Home Assistant.
func (c *Client) UpdatePerson(ctx context.Context, personID string, fields PersonFields) (*PersonEntry, error) {
	params := personParams(fields)
	params["person_id"] = personID
	var entry PersonEntry
	if err := c.WSCommand(ctx, "person/update", params, &entry); err != nil {
		return nil, fmt.Errorf("cannot update Home Assistant person %s: %w", personID, err)
	}
	return &entry, nil
}

// DeletePerson deletes a storage person via person/delete. A missing person is
// not an error.
func (c *Client) DeletePerson(ctx context.Context, personID string) error {
	err := c.WSCommand(ctx, "person/delete", map[string]any{"person_id": personID}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	return fmt.Errorf("cannot delete Home Assistant person %s: %w", personID, err)
}
