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
)

// Known Home Assistant Assist assistants.
const (
	AssistantConversation    = "conversation"
	AssistantGoogleAssistant = "cloud.google_assistant"
	AssistantAmazonAlexa     = "cloud.alexa"
)

// ListExposedEntities returns Home Assistant's exposed_entities map: entity_id
// -> assistant -> true. Absent entities or assistants are not exposed.
func (c *Client) ListExposedEntities(ctx context.Context) (map[string]map[string]bool, error) {
	var result struct {
		ExposedEntities map[string]map[string]bool `json:"exposed_entities"`
	}
	if err := c.WSCommand(ctx, "homeassistant/expose_entity/list", nil, &result); err != nil {
		return nil, fmt.Errorf("cannot list exposed entities: %w", err)
	}
	if result.ExposedEntities == nil {
		result.ExposedEntities = map[string]map[string]bool{}
	}
	return result.ExposedEntities, nil
}

// ExposeEntity sets should_expose for the listed assistants and entity IDs.
// Assistants not listed are not modified.
func (c *Client) ExposeEntity(ctx context.Context, assistants, entityIDs []string, shouldExpose bool) error {
	params := map[string]any{
		"assistants":    assistants,
		"entity_ids":    entityIDs,
		"should_expose": shouldExpose,
	}
	if err := c.WSCommand(ctx, "homeassistant/expose_entity", params, nil); err != nil {
		return fmt.Errorf("cannot set entity exposure: %w", err)
	}
	return nil
}
