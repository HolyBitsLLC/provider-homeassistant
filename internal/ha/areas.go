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

// Area is an entry of the Home Assistant area registry.
type Area struct {
	AreaID              string   `json:"area_id"`
	Name                string   `json:"name"`
	Aliases             []string `json:"aliases"`
	FloorID             *string  `json:"floor_id"`
	Icon                *string  `json:"icon"`
	Labels              []string `json:"labels"`
	Picture             *string  `json:"picture"`
	TemperatureEntityID *string  `json:"temperature_entity_id"`
	HumidityEntityID    *string  `json:"humidity_entity_id"`
}

// AreaFields are the writable fields of an area.
type AreaFields struct {
	Name                string
	Aliases             []string
	FloorID             *string
	Icon                *string
	Labels              []string
	Picture             *string
	TemperatureEntityID *string
	HumidityEntityID    *string
}

// ListAreas returns every entry of the area registry.
func (c *Client) ListAreas(ctx context.Context) ([]Area, error) {
	var areas []Area
	if err := c.WSCommand(ctx, "config/area_registry/list", nil, &areas); err != nil {
		return nil, fmt.Errorf("cannot list areas: %w", err)
	}
	return areas, nil
}

// CreateArea creates an area and returns it including its generated area_id.
func (c *Client) CreateArea(ctx context.Context, f AreaFields) (*Area, error) {
	params := map[string]any{
		"name":                  f.Name,
		"aliases":               nonNilStrings(f.Aliases),
		"labels":                nonNilStrings(f.Labels),
		"picture":               f.Picture,
		"temperature_entity_id": f.TemperatureEntityID,
		"humidity_entity_id":    f.HumidityEntityID,
	}
	// The create schema accepts floor_id and icon only as strings (not null).
	if f.FloorID != nil {
		params["floor_id"] = *f.FloorID
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	var area Area
	if err := c.WSCommand(ctx, "config/area_registry/create", params, &area); err != nil {
		return nil, fmt.Errorf("cannot create area %q: %w", f.Name, err)
	}
	if area.AreaID == "" {
		return nil, fmt.Errorf("cannot create area %q: Home Assistant returned no area_id", f.Name)
	}
	return &area, nil
}

// UpdateArea updates the area with areaID and returns the stored area. Null
// fields clear nullable settings.
func (c *Client) UpdateArea(ctx context.Context, areaID string, f AreaFields) (*Area, error) {
	params := map[string]any{
		"area_id":               areaID,
		"name":                  f.Name,
		"aliases":               nonNilStrings(f.Aliases),
		"floor_id":              f.FloorID,
		"icon":                  f.Icon,
		"labels":                nonNilStrings(f.Labels),
		"picture":               f.Picture,
		"temperature_entity_id": f.TemperatureEntityID,
		"humidity_entity_id":    f.HumidityEntityID,
	}
	var area Area
	if err := c.WSCommand(ctx, "config/area_registry/update", params, &area); err != nil {
		return nil, fmt.Errorf("cannot update area %s: %w", areaID, err)
	}
	return &area, nil
}

// DeleteArea deletes the area with areaID. A missing area is not an error.
func (c *Client) DeleteArea(ctx context.Context, areaID string) error {
	err := c.WSCommand(ctx, "config/area_registry/delete", map[string]any{"area_id": areaID}, nil)
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	// Home Assistant reports a missing area as invalid_info; confirm by listing.
	areas, listErr := c.ListAreas(ctx)
	if listErr == nil {
		found := false
		for _, a := range areas {
			if a.AreaID == areaID {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return fmt.Errorf("cannot delete area %s: %w", areaID, err)
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
