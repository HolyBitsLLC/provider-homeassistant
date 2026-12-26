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

// Home Assistant storage-collection helper resources expose WebSocket
// commands named "<domain>/list", "<domain>/create", "<domain>/update", and
// "<domain>/delete". List items carry their server-generated id in "id", while
// update and delete take the item ID as "<domain>_id" (see
// homeassistant.helpers.collection.StorageCollectionWebsocket). These wrappers
// centralize that protocol.

func (c *Client) storageList(ctx context.Context, domain string, result any) error {
	if err := c.WSCommand(ctx, domain+"/list", nil, result); err != nil {
		return fmt.Errorf("cannot list %s helpers: %w", domain, err)
	}
	return nil
}

func (c *Client) storageCreate(ctx context.Context, domain string, params map[string]any, result any) error {
	if err := c.WSCommand(ctx, domain+"/create", params, result); err != nil {
		return fmt.Errorf("cannot create %s helper %q: %w", domain, params["name"], err)
	}
	return nil
}

func (c *Client) storageUpdate(ctx context.Context, domain, id string, params map[string]any, result any) error {
	params[domain+"_id"] = id
	if err := c.WSCommand(ctx, domain+"/update", params, result); err != nil {
		return fmt.Errorf("cannot update %s helper %s: %w", domain, id, err)
	}
	return nil
}

func storageDelete[T any](c *Client, ctx context.Context, domain, id string, list func(context.Context) ([]T, error), idOf func(T) string) error {
	err := c.WSCommand(ctx, domain+"/delete", map[string]any{domain + "_id": id}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	// Home Assistant may report a missing item with a different error code;
	// confirm by listing before surfacing the error.
	items, listErr := list(ctx)
	if listErr == nil {
		found := false
		for _, item := range items {
			if idOf(item) == id {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return fmt.Errorf("cannot delete %s helper %s: %w", domain, id, err)
}

func requireStorageID(domain, name, id string) error {
	if id == "" {
		return fmt.Errorf("cannot create %s helper %q: Home Assistant returned no id", domain, name)
	}
	return nil
}
