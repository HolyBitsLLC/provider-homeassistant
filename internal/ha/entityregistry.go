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

// EntityRegistryEntry is an entry of the Home Assistant entity registry as
// returned by config/entity_registry/get (extended_dict).
type EntityRegistryEntry struct {
	EntityID     string    `json:"entity_id"`
	ID           string    `json:"id"`
	Platform     string    `json:"platform"`
	OriginalName string    `json:"original_name"`
	Name         *string   `json:"name"`
	Icon         *string   `json:"icon"`
	AreaID       *string   `json:"area_id"`
	Labels       []string  `json:"labels"`
	HiddenBy     *string   `json:"hidden_by"`
	DisabledBy   *string   `json:"disabled_by"`
	Aliases      []*string `json:"aliases"`
}

// ObservedAliases returns the plain-string aliases of the entry. Computed-name
// aliases (serialized by Home Assistant as null) are represented as empty
// strings so drift detection can detect them when aliases are managed with an
// explicit list.
func (e EntityRegistryEntry) ObservedAliases() []string {
	out := make([]string, 0, len(e.Aliases))
	for _, a := range e.Aliases {
		if a == nil {
			out = append(out, "")
			continue
		}
		out = append(out, *a)
	}
	return out
}

// OptionalString is a nullable string update field. A non-nil OptionalString
// with a nil Value sends an explicit JSON null (clearing the override).
type OptionalString struct {
	Value *string
}

// EntityRegistryUpdate contains only the entity registry fields to change.
// Nil fields are not sent to Home Assistant.
type EntityRegistryUpdate struct {
	Name     *OptionalString
	Icon     *OptionalString
	AreaID   *OptionalString
	Labels   *[]string
	Aliases  *[]string
	Hidden   *bool
	Disabled *bool
}

// GetEntityRegistryEntry returns one entity registry entry. errors.Is(err,
// ErrNotFound) is true when the entity does not exist.
func (c *Client) GetEntityRegistryEntry(ctx context.Context, entityID string) (*EntityRegistryEntry, error) {
	var entry EntityRegistryEntry
	if err := c.WSCommand(ctx, "config/entity_registry/get", map[string]any{"entity_id": entityID}, &entry); err != nil {
		return nil, fmt.Errorf("cannot get Home Assistant entity registry entry %s: %w", entityID, err)
	}
	if entry.EntityID == "" {
		return nil, fmt.Errorf("cannot get Home Assistant entity registry entry %s: response contained no entity_id", entityID)
	}
	return &entry, nil
}

// ListEntityRegistryEntries returns every entity registry entry.
func (c *Client) ListEntityRegistryEntries(ctx context.Context) ([]EntityRegistryEntry, error) {
	var entries []EntityRegistryEntry
	if err := c.WSCommand(ctx, "config/entity_registry/list", nil, &entries); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant entity registry entries: %w", err)
	}
	return entries, nil
}

// UpdateEntityRegistryEntry updates the provided fields of an entity registry
// entry and returns the updated entry. Nil update fields are not sent.
func (c *Client) UpdateEntityRegistryEntry(ctx context.Context, entityID string, update EntityRegistryUpdate) (*EntityRegistryEntry, error) {
	params := map[string]any{"entity_id": entityID}
	if update.Name != nil {
		params["name"] = update.Name.Value
	}
	if update.Icon != nil {
		params["icon"] = update.Icon.Value
	}
	if update.AreaID != nil {
		params["area_id"] = update.AreaID.Value
	}
	if update.Labels != nil {
		params["labels"] = nonNilStrings(*update.Labels)
	}
	if update.Aliases != nil {
		params["aliases"] = nonNilStrings(*update.Aliases)
	}
	if update.Hidden != nil {
		if *update.Hidden {
			params["hidden_by"] = "user"
		} else {
			params["hidden_by"] = nil
		}
	}
	if update.Disabled != nil {
		if *update.Disabled {
			params["disabled_by"] = "user"
		} else {
			params["disabled_by"] = nil
		}
	}

	var raw json.RawMessage
	if err := c.WSCommand(ctx, "config/entity_registry/update", params, &raw); err != nil {
		return nil, fmt.Errorf("cannot update Home Assistant entity registry entry %s: %w", entityID, err)
	}
	var wrapped struct {
		EntityEntry *EntityRegistryEntry `json:"entity_entry"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil && wrapped.EntityEntry != nil && wrapped.EntityEntry.EntityID != "" {
		return wrapped.EntityEntry, nil
	}
	var direct EntityRegistryEntry
	if err := json.Unmarshal(raw, &direct); err == nil && direct.EntityID != "" {
		return &direct, nil
	}
	return nil, fmt.Errorf("cannot update Home Assistant entity registry entry %s: response contained no entity entry", entityID)
}
