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
	"fmt"
	"strings"
)

const inputTextDomain = "input_text"

// InputTextEntry is an item of the Home Assistant input_text storage
// collection. Initial may contain sensitive text (for example when Mode is
// "password") and must never be written to status, logs, or error messages.
type InputTextEntry struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Min               int     `json:"min"`
	Max               int64   `json:"max"`
	Initial           string  `json:"initial"`
	Icon              *string `json:"icon"`
	UnitOfMeasurement *string `json:"unit_of_measurement"`
	Pattern           *string `json:"pattern"`
	Mode              string  `json:"mode"`
}

// InputTextFields are the writable fields of an input_text helper. Initial is
// sensitive and must never be logged or written to status.
type InputTextFields struct {
	Name              string
	Min               *int
	Max               *int64
	Initial           *string
	Icon              *string
	UnitOfMeasurement *string
	Pattern           *string
	Mode              *string
}

// InputTextParams builds the write payload. Initial is only included when the
// caller explicitly set it; omitting it on update resets it to "".
func inputTextParams(f InputTextFields) map[string]any {
	params := map[string]any{"name": f.Name}
	if f.Min != nil {
		params["min"] = *f.Min
	}
	if f.Max != nil {
		params["max"] = *f.Max
	}
	if f.Initial != nil {
		params["initial"] = *f.Initial
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	if f.UnitOfMeasurement != nil {
		params["unit_of_measurement"] = *f.UnitOfMeasurement
	}
	if f.Pattern != nil {
		params["pattern"] = *f.Pattern
	}
	if f.Mode != nil {
		params["mode"] = *f.Mode
	}
	return params
}

// redactInputTextError removes the initial value from any error returned by
// Home Assistant, because HA validation messages for input_text can echo the
// submitted value.
func redactInputTextError(err error, initial *string) error {
	if err == nil || initial == nil || *initial == "" {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, *initial) {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(msg, *initial, "[redacted]"))
}

// ListInputTexts returns every input_text helper.
func (c *Client) ListInputTexts(ctx context.Context) ([]InputTextEntry, error) {
	var entries []InputTextEntry
	if err := c.storageList(ctx, inputTextDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateInputText creates an input_text helper and returns it including its
// generated id. Errors never include the initial value.
func (c *Client) CreateInputText(ctx context.Context, f InputTextFields) (*InputTextEntry, error) {
	var entry InputTextEntry
	if err := c.storageCreate(ctx, inputTextDomain, inputTextParams(f), &entry); err != nil {
		return nil, redactInputTextError(err, f.Initial)
	}
	if err := requireStorageID(inputTextDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateInputText updates the input_text helper with id and returns the
// stored item. Nil optional fields are omitted and reset to Home Assistant
// defaults. Errors never include the initial value.
func (c *Client) UpdateInputText(ctx context.Context, id string, f InputTextFields) (*InputTextEntry, error) {
	var entry InputTextEntry
	if err := c.storageUpdate(ctx, inputTextDomain, id, inputTextParams(f), &entry); err != nil {
		return nil, redactInputTextError(err, f.Initial)
	}
	return &entry, nil
}

// DeleteInputText deletes the input_text helper with id. A missing helper is
// not an error.
func (c *Client) DeleteInputText(ctx context.Context, id string) error {
	return storageDelete(c, ctx, inputTextDomain, id, c.ListInputTexts, func(e InputTextEntry) string { return e.ID })
}
