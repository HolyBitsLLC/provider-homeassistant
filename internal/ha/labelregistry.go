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

// LabelEntry is an entry of the Home Assistant label registry.
type LabelEntry struct {
	LabelID     string  `json:"label_id"`
	Name        string  `json:"name"`
	Color       *string `json:"color"`
	Description *string `json:"description"`
	Icon        *string `json:"icon"`
}

// LabelFields are the writable fields of a label. Nil fields clear those
// settings.
type LabelFields struct {
	Name        string
	Color       *string
	Description *string
	Icon        *string
}

// ListLabels returns every entry of the label registry.
func (c *Client) ListLabels(ctx context.Context) ([]LabelEntry, error) {
	var labels []LabelEntry
	if err := c.WSCommand(ctx, "config/label_registry/list", nil, &labels); err != nil {
		return nil, fmt.Errorf("cannot list labels: %w", err)
	}
	return labels, nil
}

// CreateLabel creates a label and returns it including its generated label_id.
func (c *Client) CreateLabel(ctx context.Context, f LabelFields) (*LabelEntry, error) {
	params := map[string]any{
		"name":        f.Name,
		"color":       f.Color,
		"description": f.Description,
		"icon":        f.Icon,
	}
	var label LabelEntry
	if err := c.WSCommand(ctx, "config/label_registry/create", params, &label); err != nil {
		return nil, fmt.Errorf("cannot create label %q: %w", f.Name, err)
	}
	if label.LabelID == "" {
		return nil, fmt.Errorf("cannot create label %q: Home Assistant returned no label_id", f.Name)
	}
	return &label, nil
}

// UpdateLabel updates the label with labelID and returns the stored label.
// Nil fields clear those settings.
func (c *Client) UpdateLabel(ctx context.Context, labelID string, f LabelFields) (*LabelEntry, error) {
	params := map[string]any{
		"label_id":    labelID,
		"name":        f.Name,
		"color":       f.Color,
		"description": f.Description,
		"icon":        f.Icon,
	}
	var label LabelEntry
	if err := c.WSCommand(ctx, "config/label_registry/update", params, &label); err != nil {
		return nil, fmt.Errorf("cannot update label %s: %w", labelID, err)
	}
	return &label, nil
}

// DeleteLabel deletes the label with labelID. A missing label is not an error.
func (c *Client) DeleteLabel(ctx context.Context, labelID string) error {
	err := c.WSCommand(ctx, "config/label_registry/delete", map[string]any{"label_id": labelID}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	// Home Assistant reports a missing label as invalid_info; confirm by listing.
	labels, listErr := c.ListLabels(ctx)
	if listErr == nil {
		found := false
		for _, l := range labels {
			if l.LabelID == labelID {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return fmt.Errorf("cannot delete label %s: %w", labelID, err)
}
