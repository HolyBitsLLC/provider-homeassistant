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

// EnergyPreferences is the raw energy/get_prefs / energy/save_prefs result
// object. Keys include energy_sources, device_consumption,
// device_consumption_water, and device_consumption_gas.
type EnergyPreferences map[string]json.RawMessage

// EnergyPreferencesUpdate carries the optional top-level arrays accepted by
// energy/save_prefs. A nil field is omitted from the command and therefore left
// unchanged by Home Assistant; an empty JSON array clears that field.
type EnergyPreferencesUpdate struct {
	EnergySources          json.RawMessage
	DeviceConsumption      json.RawMessage
	DeviceConsumptionWater json.RawMessage
	DeviceConsumptionGas   json.RawMessage
}

func (u EnergyPreferencesUpdate) params() map[string]any {
	params := map[string]any{}
	if len(u.EnergySources) > 0 {
		params["energy_sources"] = json.RawMessage(u.EnergySources)
	}
	if len(u.DeviceConsumption) > 0 {
		params["device_consumption"] = json.RawMessage(u.DeviceConsumption)
	}
	if len(u.DeviceConsumptionWater) > 0 {
		params["device_consumption_water"] = json.RawMessage(u.DeviceConsumptionWater)
	}
	if len(u.DeviceConsumptionGas) > 0 {
		params["device_consumption_gas"] = json.RawMessage(u.DeviceConsumptionGas)
	}
	return params
}

// GetEnergyPreferences reads the singleton energy preferences via
// energy/get_prefs. If no preferences have ever been saved Home Assistant
// returns WS error code not_found ("No prefs"); errors.Is(err, ErrNotFound) is
// true in that case.
func (c *Client) GetEnergyPreferences(ctx context.Context) (EnergyPreferences, error) {
	var prefs EnergyPreferences
	if err := c.WSCommand(ctx, "energy/get_prefs", nil, &prefs); err != nil {
		return nil, fmt.Errorf("cannot get Home Assistant energy preferences: %w", err)
	}
	if prefs == nil {
		prefs = EnergyPreferences{}
	}
	return prefs, nil
}

// SaveEnergyPreferences updates energy preferences via energy/save_prefs.
// Only fields present in update are sent; Home Assistant leaves omitted keys
// unchanged (and initializes default empty arrays if no preferences exist yet).
// The returned result is Home Assistant's full stored preferences object.
func (c *Client) SaveEnergyPreferences(ctx context.Context, update EnergyPreferencesUpdate) (EnergyPreferences, error) {
	var prefs EnergyPreferences
	if err := c.WSCommand(ctx, "energy/save_prefs", update.params(), &prefs); err != nil {
		return nil, fmt.Errorf("cannot save Home Assistant energy preferences: %w", err)
	}
	if prefs == nil {
		prefs = EnergyPreferences{}
	}
	return prefs, nil
}
