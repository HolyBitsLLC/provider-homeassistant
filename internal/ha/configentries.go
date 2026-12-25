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
	"net/http"
	"net/url"
)

// ConfigEntry is the readable part of a Home Assistant config entry. Config
// entry inputs are write-only and are not returned by Home Assistant.
type ConfigEntry struct {
	EntryID              string  `json:"entry_id"`
	Domain               string  `json:"domain"`
	Title                string  `json:"title"`
	State                string  `json:"state"`
	Source               string  `json:"source"`
	DisabledBy           *string `json:"disabled_by"`
	Reason               *string `json:"reason"`
	ErrorReason          *string `json:"error_reason"`
	ErrorReasonTransKey  *string `json:"error_reason_translation_key"`
	SupportsOptions      bool    `json:"supports_options"`
	PrefDisableNewEntity *bool   `json:"pref_disable_new_entities,omitempty"`
	PrefDisablePolling   *bool   `json:"pref_disable_polling,omitempty"`
	SupportsUnload       bool    `json:"supports_unload,omitempty"`
	SupportsReconfigure  bool    `json:"supports_reconfigure,omitempty"`
	NumSubentries        int     `json:"num_subentries,omitempty"`
}

// ObservedErrorReason returns the error reason reported by Home Assistant,
// preferring the translation key when present.
func (e ConfigEntry) ObservedErrorReason() string {
	if e.ErrorReasonTransKey != nil && *e.ErrorReasonTransKey != "" {
		return *e.ErrorReasonTransKey
	}
	if e.ErrorReason != nil {
		return *e.ErrorReason
	}
	return ""
}

// ListConfigEntries returns config entries, optionally filtered by domain.
func (c *Client) ListConfigEntries(ctx context.Context, domain string) ([]ConfigEntry, error) {
	q := url.Values{}
	if domain != "" {
		q.Set("domain", domain)
	}
	var entries []ConfigEntry
	if err := c.doREST(ctx, http.MethodGet, "config/config_entries/entry", q, nil, &entries); err != nil {
		return nil, fmt.Errorf("cannot list config entries: %w", err)
	}
	return entries, nil
}

// GetConfigEntry returns the config entry with the given entry_id. ok is false
// if no such entry exists.
func (c *Client) GetConfigEntry(ctx context.Context, entryID string) (ConfigEntry, bool, error) {
	entries, err := c.ListConfigEntries(ctx, "")
	if err != nil {
		return ConfigEntry{}, false, err
	}
	for _, e := range entries {
		if e.EntryID == entryID {
			return e, true, nil
		}
	}
	return ConfigEntry{}, false, nil
}

// DeleteConfigEntry removes a config entry over REST. A missing entry is not
// an error.
func (c *Client) DeleteConfigEntry(ctx context.Context, entryID string) error {
	err := c.doREST(ctx, http.MethodDelete, "config/config_entries/entry/"+url.PathEscape(entryID), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot delete config entry %s: %w", entryID, err)
	}
	return nil
}

// SetConfigEntryDisabled disables (disabled=true -> disabled_by "user") or
// enables (disabled=false -> disabled_by null) a config entry over WebSocket.
func (c *Client) SetConfigEntryDisabled(ctx context.Context, entryID string, disabled bool) error {
	var disabledBy any
	if disabled {
		disabledBy = "user"
	}
	err := c.WSCommand(ctx, "config_entries/disable", map[string]any{
		"entry_id":    entryID,
		"disabled_by": disabledBy,
	}, nil)
	if err != nil {
		return fmt.Errorf("cannot set config entry %s disabled=%t: %w", entryID, disabled, err)
	}
	return nil
}

// UpdateConfigEntryTitle sets the title of a config entry over WebSocket.
func (c *Client) UpdateConfigEntryTitle(ctx context.Context, entryID, title string) error {
	var result struct {
		RequireRestart bool `json:"require_restart"`
	}
	if err := c.WSCommand(ctx, "config_entries/update", map[string]any{
		"entry_id": entryID,
		"title":    title,
	}, &result); err != nil {
		return fmt.Errorf("cannot update title of config entry %s: %w", entryID, err)
	}
	return nil
}
