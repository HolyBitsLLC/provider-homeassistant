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
	"errors"
	"fmt"
)

// Home Assistant system group IDs.
const (
	GroupIDAdmin    = "system-admin"
	GroupIDUser     = "system-users"
	GroupIDReadOnly = "system-read-only"
)

// Credential is one login credential of a Home Assistant user, by auth
// provider type (for example "homeassistant").
type Credential struct {
	Type string `json:"type"`
}

// HAUser is a Home Assistant user as reported by config/auth/list.
type HAUser struct {
	ID              string       `json:"id"`
	Username        *string      `json:"username"`
	Name            string       `json:"name"`
	IsOwner         bool         `json:"is_owner"`
	IsActive        bool         `json:"is_active"`
	LocalOnly       bool         `json:"local_only"`
	SystemGenerated bool         `json:"system_generated"`
	GroupIDs        []string     `json:"group_ids"`
	Credentials     []Credential `json:"credentials"`
}

// HasPasswordLogin reports whether the user has a homeassistant credential.
func (u HAUser) HasPasswordLogin() bool {
	for _, c := range u.Credentials {
		if c.Type == "homeassistant" {
			return true
		}
	}
	return false
}

// ListUsers returns every Home Assistant user (including the owner and
// system-generated users).
func (c *Client) ListUsers(ctx context.Context) ([]HAUser, error) {
	var users []HAUser
	if err := c.WSCommand(ctx, "config/auth/list", nil, &users); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant users: %w", err)
	}
	return users, nil
}

// parseUserResult decodes the user object returned by config/auth/create and
// config/auth/update, accepting {"user": {...}}, {"user_entry": {...}}, or a
// top-level user object.
func parseUserResult(raw json.RawMessage) (*HAUser, error) {
	var envelope struct {
		User      *HAUser `json:"user"`
		UserEntry *HAUser `json:"user_entry"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil {
		if envelope.User != nil && envelope.User.ID != "" {
			return envelope.User, nil
		}
		if envelope.UserEntry != nil && envelope.UserEntry.ID != "" {
			return envelope.UserEntry, nil
		}
	}
	var direct HAUser
	if err := json.Unmarshal(raw, &direct); err == nil && direct.ID != "" {
		return &direct, nil
	}
	// Some Home Assistant versions return just the user id string.
	var id string
	if err := json.Unmarshal(raw, &id); err == nil && id != "" {
		return &HAUser{ID: id}, nil
	}
	var byID struct {
		ID     string `json:"id"`
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(raw, &byID); err == nil {
		if byID.ID != "" {
			return &HAUser{ID: byID.ID}, nil
		}
		if byID.UserID != "" {
			return &HAUser{ID: byID.UserID}, nil
		}
	}
	return nil, fmt.Errorf("Home Assistant auth response contained no user id")
}

// CreateUser creates a user. groupIDs must be one of the system-* group IDs.
func (c *Client) CreateUser(ctx context.Context, name string, groupIDs []string, localOnly bool) (*HAUser, error) {
	params := map[string]any{
		"name":       name,
		"group_ids":  groupIDs,
		"local_only": localOnly,
	}
	var raw json.RawMessage
	if err := c.WSCommand(ctx, "config/auth/create", params, &raw); err != nil {
		return nil, fmt.Errorf("cannot create Home Assistant user: %w", err)
	}
	u, err := parseUserResult(raw)
	if err != nil {
		return nil, fmt.Errorf("cannot create Home Assistant user: %w", err)
	}
	return u, nil
}

// UserUpdateParams are the mutable fields of config/auth/update.
type UserUpdateParams struct {
	Name      string
	IsActive  bool
	GroupIDs  []string
	LocalOnly bool
}

// UpdateUser updates a user via config/auth/update.
func (c *Client) UpdateUser(ctx context.Context, userID string, p UserUpdateParams) (*HAUser, error) {
	params := map[string]any{
		"user_id":    userID,
		"name":       p.Name,
		"is_active":  p.IsActive,
		"group_ids":  p.GroupIDs,
		"local_only": p.LocalOnly,
	}
	var raw json.RawMessage
	if err := c.WSCommand(ctx, "config/auth/update", params, &raw); err != nil {
		return nil, fmt.Errorf("cannot update Home Assistant user %s: %w", userID, err)
	}
	u, err := parseUserResult(raw)
	if err != nil {
		return nil, fmt.Errorf("cannot update Home Assistant user %s: %w", userID, err)
	}
	return u, nil
}

// DeleteUser deletes a user via config/auth/delete. A user that is already
// gone is not an error.
func (c *Client) DeleteUser(ctx context.Context, userID string) error {
	err := c.WSCommand(ctx, "config/auth/delete", map[string]any{"user_id": userID}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	var wsErr *WSError
	if errors.As(err, &wsErr) {
		switch wsErr.Code {
		case "not_found":
			return nil
		case "no_delete_self":
			return fmt.Errorf("cannot delete Home Assistant user %s: Home Assistant does not allow deleting the token's own user: %w", userID, err)
		case "cannot_delete_owner":
			return fmt.Errorf("cannot delete Home Assistant user %s: Home Assistant does not allow deleting the owner: %w", userID, err)
		case "cannot_modify_system_generated":
			return fmt.Errorf("cannot delete Home Assistant user %s: system-generated users cannot be deleted: %w", userID, err)
		}
	}
	return fmt.Errorf("cannot delete Home Assistant user %s: %w", userID, err)
}

// CreateHomeAssistantCredential creates a username/password login for a user
// that has no homeassistant credential yet. The password is sent only in the
// WebSocket request payload and is never logged or included in errors.
func (c *Client) CreateHomeAssistantCredential(ctx context.Context, userID, username, password string) error {
	params := map[string]any{
		"user_id":  userID,
		"username": username,
		"password": password,
	}
	if err := c.WSCommand(ctx, "config/auth_provider/homeassistant/create", params, nil); err != nil {
		return fmt.Errorf("cannot create Home Assistant password login %q for user %s: %w", username, userID, err)
	}
	return nil
}

// ChangeHomeAssistantUsername renames a user's homeassistant login. Home
// Assistant requires the owner's token for this operation.
func (c *Client) ChangeHomeAssistantUsername(ctx context.Context, userID, username string) error {
	params := map[string]any{
		"user_id":  userID,
		"username": username,
	}
	if err := c.WSCommand(ctx, "config/auth_provider/homeassistant/admin_change_username", params, nil); err != nil {
		return fmt.Errorf("cannot change Home Assistant username for user %s: %w", userID, err)
	}
	return nil
}

// ChangeHomeAssistantPassword sets a user's homeassistant password. Home
// Assistant requires the owner's token for this operation.
func (c *Client) ChangeHomeAssistantPassword(ctx context.Context, userID, password string) error {
	params := map[string]any{
		"user_id":  userID,
		"password": password,
	}
	if err := c.WSCommand(ctx, "config/auth_provider/homeassistant/admin_change_password", params, nil); err != nil {
		return fmt.Errorf("cannot change Home Assistant password for user %s: %w", userID, err)
	}
	return nil
}
