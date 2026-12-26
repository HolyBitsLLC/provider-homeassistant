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
	"encoding/json"
	"fmt"
)

// DeviceEntry is an entry of the Home Assistant device registry as returned
// by config/device_registry/list and config/device_registry/update.
type DeviceEntry struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	NameByUser *string  `json:"name_by_user"`
	AreaID     *string  `json:"area_id"`
	Labels     []string `json:"labels"`
	DisabledBy *string  `json:"disabled_by"`
}

// DeviceUpdate contains only the device registry fields to change. Nil fields
// are not sent to Home Assistant.
type DeviceUpdate struct {
	NameByUser *OptionalString
	AreaID     *OptionalString
	Labels     *[]string
	Disabled   *bool
}

// ListDevices returns every entry of the device registry (including child
// devices).
func (c *Client) ListDevices(ctx context.Context) ([]DeviceEntry, error) {
	var devices []DeviceEntry
	if err := c.WSCommand(ctx, "config/device_registry/list", nil, &devices); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant devices: %w", err)
	}
	return devices, nil
}

// UpdateDevice updates the provided fields of a device registry entry and
// returns the updated device. Nil update fields are not sent.
func (c *Client) UpdateDevice(ctx context.Context, deviceID string, update DeviceUpdate) (*DeviceEntry, error) {
	params := map[string]any{"device_id": deviceID}
	if update.NameByUser != nil {
		params["name_by_user"] = update.NameByUser.Value
	}
	if update.AreaID != nil {
		params["area_id"] = update.AreaID.Value
	}
	if update.Labels != nil {
		params["labels"] = nonNilStrings(*update.Labels)
	}
	if update.Disabled != nil {
		if *update.Disabled {
			params["disabled_by"] = "user"
		} else {
			params["disabled_by"] = nil
		}
	}

	var raw json.RawMessage
	if err := c.WSCommand(ctx, "config/device_registry/update", params, &raw); err != nil {
		return nil, fmt.Errorf("cannot update Home Assistant device %s: %w", deviceID, err)
	}
	var device DeviceEntry
	if err := json.Unmarshal(raw, &device); err == nil && device.ID != "" {
		return &device, nil
	}
	return nil, fmt.Errorf("cannot update Home Assistant device %s: response contained no device entry", deviceID)
}

// GetDevice returns the device registry entry with deviceID. ok is false when
// no such device exists.
func (c *Client) GetDevice(ctx context.Context, deviceID string) (*DeviceEntry, bool, error) {
	devices, err := c.ListDevices(ctx)
	if err != nil {
		return nil, false, err
	}
	for i := range devices {
		if devices[i].ID == deviceID {
			d := devices[i]
			d.Labels = append([]string(nil), devices[i].Labels...)
			return &d, true, nil
		}
	}
	return nil, false, nil
}
