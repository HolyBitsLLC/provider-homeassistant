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

// FloorEntry is an entry of the Home Assistant floor registry.
type FloorEntry struct {
	FloorID string   `json:"floor_id"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
	Icon    *string  `json:"icon"`
	Level   *int     `json:"level"`
}

// FloorFields are the writable fields of a floor. Nil Icon and Level clear
// those settings.
type FloorFields struct {
	Name    string
	Aliases []string
	Icon    *string
	Level   *int
}

// ListFloors returns every entry of the floor registry.
func (c *Client) ListFloors(ctx context.Context) ([]FloorEntry, error) {
	var floors []FloorEntry
	if err := c.WSCommand(ctx, "config/floor_registry/list", nil, &floors); err != nil {
		return nil, fmt.Errorf("cannot list floors: %w", err)
	}
	return floors, nil
}

// CreateFloor creates a floor and returns it including its generated floor_id.
func (c *Client) CreateFloor(ctx context.Context, f FloorFields) (*FloorEntry, error) {
	params := map[string]any{
		"name":    f.Name,
		"aliases": nonNilStrings(f.Aliases),
		"icon":    f.Icon,
		"level":   f.Level,
	}
	var floor FloorEntry
	if err := c.WSCommand(ctx, "config/floor_registry/create", params, &floor); err != nil {
		return nil, fmt.Errorf("cannot create floor %q: %w", f.Name, err)
	}
	if floor.FloorID == "" {
		return nil, fmt.Errorf("cannot create floor %q: Home Assistant returned no floor_id", f.Name)
	}
	return &floor, nil
}

// UpdateFloor updates the floor with floorID and returns the stored floor.
// Nil Icon and Level clear those settings.
func (c *Client) UpdateFloor(ctx context.Context, floorID string, f FloorFields) (*FloorEntry, error) {
	params := map[string]any{
		"floor_id": floorID,
		"name":     f.Name,
		"aliases":  nonNilStrings(f.Aliases),
		"icon":     f.Icon,
		"level":    f.Level,
	}
	var floor FloorEntry
	if err := c.WSCommand(ctx, "config/floor_registry/update", params, &floor); err != nil {
		return nil, fmt.Errorf("cannot update floor %s: %w", floorID, err)
	}
	return &floor, nil
}

// DeleteFloor deletes the floor with floorID. A missing floor is not an error.
func (c *Client) DeleteFloor(ctx context.Context, floorID string) error {
	err := c.WSCommand(ctx, "config/floor_registry/delete", map[string]any{"floor_id": floorID}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	// Home Assistant reports a missing floor as invalid_info; confirm by listing.
	floors, listErr := c.ListFloors(ctx)
	if listErr == nil {
		found := false
		for _, f := range floors {
			if f.FloorID == floorID {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return fmt.Errorf("cannot delete floor %s: %w", floorID, err)
}
