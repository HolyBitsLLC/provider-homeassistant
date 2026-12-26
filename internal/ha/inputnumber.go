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

const inputNumberDomain = "input_number"

// InputNumberEntry is an item of the Home Assistant input_number storage
// collection. Step and Mode include Home Assistant defaults (1 and "slider").
type InputNumberEntry struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Min               float64  `json:"min"`
	Max               float64  `json:"max"`
	Initial           *float64 `json:"initial"`
	Step              float64  `json:"step"`
	Icon              *string  `json:"icon"`
	UnitOfMeasurement *string  `json:"unit_of_measurement"`
	DeviceClass       *string  `json:"device_class"`
	Mode              string   `json:"mode"`
}

// InputNumberFields are the writable fields of an input_number helper.
type InputNumberFields struct {
	Name              string
	Min               float64
	Max               float64
	Initial           *float64
	Step              *float64
	Icon              *string
	UnitOfMeasurement *string
	DeviceClass       *string
	Mode              *string
}

func inputNumberParams(f InputNumberFields) map[string]any {
	params := map[string]any{
		"name": f.Name,
		"min":  f.Min,
		"max":  f.Max,
	}
	if f.Initial != nil {
		params["initial"] = *f.Initial
	}
	if f.Step != nil {
		params["step"] = *f.Step
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	if f.UnitOfMeasurement != nil {
		params["unit_of_measurement"] = *f.UnitOfMeasurement
	}
	if f.DeviceClass != nil {
		params["device_class"] = *f.DeviceClass
	}
	if f.Mode != nil {
		params["mode"] = *f.Mode
	}
	return params
}

// ListInputNumbers returns every input_number helper.
func (c *Client) ListInputNumbers(ctx context.Context) ([]InputNumberEntry, error) {
	var entries []InputNumberEntry
	if err := c.storageList(ctx, inputNumberDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateInputNumber creates an input_number helper and returns it including
// its generated id.
func (c *Client) CreateInputNumber(ctx context.Context, f InputNumberFields) (*InputNumberEntry, error) {
	var entry InputNumberEntry
	if err := c.storageCreate(ctx, inputNumberDomain, inputNumberParams(f), &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(inputNumberDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateInputNumber updates the input_number helper with id and returns the
// stored item. Nil optional fields are omitted and reset to Home Assistant
// defaults (step 1, mode "slider", unset icon/unit/device class).
func (c *Client) UpdateInputNumber(ctx context.Context, id string, f InputNumberFields) (*InputNumberEntry, error) {
	var entry InputNumberEntry
	if err := c.storageUpdate(ctx, inputNumberDomain, id, inputNumberParams(f), &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteInputNumber deletes the input_number helper with id. A missing helper
// is not an error.
func (c *Client) DeleteInputNumber(ctx context.Context, id string) error {
	return storageDelete(c, ctx, inputNumberDomain, id, c.ListInputNumbers, func(e InputNumberEntry) string { return e.ID })
}
