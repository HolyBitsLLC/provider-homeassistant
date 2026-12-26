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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Lovelace modes and resource types verified against Home Assistant 2026.12
// components/lovelace/const.py.
const (
	LovelaceModeStorage = "storage"
	LovelaceModeYAML    = "yaml"

	LovelaceResourceTypeJS     = "js"
	LovelaceResourceTypeCSS    = "css"
	LovelaceResourceTypeModule = "module"
	LovelaceResourceTypeHTML   = "html"
)

// DashboardEntry is the metadata of a Lovelace dashboard as returned by
// lovelace/dashboards/list, create, and update. Mode is "storage" for
// dashboards backed by storage and "yaml" for YAML-configured dashboards.
type DashboardEntry struct {
	ID            string  `json:"id"`
	URLPath       string  `json:"url_path"`
	Title         string  `json:"title"`
	Icon          *string `json:"icon"`
	ShowInSidebar bool    `json:"show_in_sidebar"`
	RequireAdmin  bool    `json:"require_admin"`
	Mode          string  `json:"mode"`
}

// DashboardFields are the writable metadata fields for lovelace/dashboards.
// Nil optional fields are omitted from create so Home Assistant applies its
// defaults (icon unset, show_in_sidebar true, require_admin false).
type DashboardFields struct {
	URLPath       string
	Title         string
	Icon          *string
	ShowInSidebar *bool
	RequireAdmin  *bool
}

// DashboardUpdate are the mutable metadata fields for
// lovelace/dashboards/update. Icon nil means "not sent" (preserve), while a
// non-nil OptionalString with nil Value sends JSON null to remove the icon.
type DashboardUpdate struct {
	Title         string
	Icon          *OptionalString
	ShowInSidebar *bool
	RequireAdmin  *bool
}

// LovelaceResourceEntry is an entry of the storage-mode Lovelace resource
// collection. Home Assistant stores the resource type under "type" but accepts
// it as "res_type" in create/update commands.
type LovelaceResourceEntry struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Type string `json:"type"`
}

// LovelaceResourceFields are the writable fields of a Lovelace resource.
type LovelaceResourceFields struct {
	URL     string
	ResType string
}

func isConfigNotFoundError(err error) bool {
	var wsErr *WSError
	return errors.As(err, &wsErr) && wsErr.Code == "config_not_found"
}

// GetLovelaceInfo returns the configured Lovelace resource_mode ("storage" or
// "yaml") via lovelace/info.
func (c *Client) GetLovelaceInfo(ctx context.Context) (string, error) {
	var result struct {
		ResourceMode string `json:"resource_mode"`
	}
	if err := c.WSCommand(ctx, "lovelace/info", nil, &result); err != nil {
		return "", fmt.Errorf("cannot get Home Assistant lovelace info: %w", err)
	}
	return result.ResourceMode, nil
}

// ListDashboards returns Lovelace dashboard metadata via
// lovelace/dashboards/list. Home Assistant includes both storage and YAML
// dashboards in this listing.
func (c *Client) ListDashboards(ctx context.Context) ([]DashboardEntry, error) {
	var dashboards []DashboardEntry
	if err := c.WSCommand(ctx, "lovelace/dashboards/list", nil, &dashboards); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant dashboards: %w", err)
	}
	return dashboards, nil
}

// CreateDashboard creates a storage-mode dashboard via
// lovelace/dashboards/create. It never passes allow_single_word; Home
// Assistant therefore requires url_path to contain a hyphen.
func (c *Client) CreateDashboard(ctx context.Context, fields DashboardFields) (*DashboardEntry, error) {
	params := map[string]any{
		"url_path": fields.URLPath,
		"title":    fields.Title,
	}
	if fields.Icon != nil && *fields.Icon != "" {
		params["icon"] = *fields.Icon
	}
	if fields.ShowInSidebar != nil {
		params["show_in_sidebar"] = *fields.ShowInSidebar
	}
	if fields.RequireAdmin != nil {
		params["require_admin"] = *fields.RequireAdmin
	}
	var entry DashboardEntry
	if err := c.WSCommand(ctx, "lovelace/dashboards/create", params, &entry); err != nil {
		return nil, fmt.Errorf("cannot create Home Assistant dashboard %q: %w", fields.URLPath, err)
	}
	if entry.URLPath == "" && entry.ID == "" {
		return nil, fmt.Errorf("cannot create Home Assistant dashboard %q: Home Assistant returned no dashboard entry", fields.URLPath)
	}
	return &entry, nil
}

// UpdateDashboard updates dashboard metadata via lovelace/dashboards/update.
// Title is always sent; nil Update optional fields are not sent.
func (c *Client) UpdateDashboard(ctx context.Context, dashboardID string, update DashboardUpdate) (*DashboardEntry, error) {
	params := map[string]any{
		"dashboard_id": dashboardID,
		"title":        update.Title,
	}
	if update.Icon != nil {
		if update.Icon.Value == nil {
			params["icon"] = nil
		} else {
			params["icon"] = *update.Icon.Value
		}
	}
	if update.ShowInSidebar != nil {
		params["show_in_sidebar"] = *update.ShowInSidebar
	}
	if update.RequireAdmin != nil {
		params["require_admin"] = *update.RequireAdmin
	}
	var entry DashboardEntry
	if err := c.WSCommand(ctx, "lovelace/dashboards/update", params, &entry); err != nil {
		return nil, fmt.Errorf("cannot update Home Assistant dashboard %s: %w", dashboardID, err)
	}
	return &entry, nil
}

// DeleteDashboard deletes a storage-mode dashboard via
// lovelace/dashboards/delete. Home Assistant removes the dashboard's stored
// Lovelace config as part of the collection change listener. A missing
// dashboard is not an error.
func (c *Client) DeleteDashboard(ctx context.Context, dashboardID string) error {
	err := c.WSCommand(ctx, "lovelace/dashboards/delete", map[string]any{"dashboard_id": dashboardID}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	return fmt.Errorf("cannot delete Home Assistant dashboard %s: %w", dashboardID, err)
}

// GetDashboardConfig reads a dashboard's Lovelace config via lovelace/config.
// found is false when Home Assistant has no saved config for the dashboard
// (config_not_found, "No config found.").
func (c *Client) GetDashboardConfig(ctx context.Context, urlPath string) (raw []byte, found bool, err error) {
	var result json.RawMessage
	err = c.WSCommand(ctx, "lovelace/config", map[string]any{
		"url_path": urlPath,
		"force":    false,
	}, &result)
	if err != nil {
		if isConfigNotFoundError(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("cannot get Home Assistant dashboard config %q: %w", urlPath, err)
	}
	trimmed := bytes.TrimSpace(result)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false, nil
	}
	return append([]byte(nil), trimmed...), true, nil
}

// SaveDashboardConfig saves a dashboard's Lovelace config via
// lovelace/config/save. config must be a JSON object.
func (c *Client) SaveDashboardConfig(ctx context.Context, urlPath string, config []byte) error {
	if len(bytes.TrimSpace(config)) == 0 {
		return fmt.Errorf("cannot save Home Assistant dashboard config %q: config is empty", urlPath)
	}
	params := map[string]any{
		"url_path": urlPath,
		"config":   json.RawMessage(config),
	}
	if err := c.WSCommand(ctx, "lovelace/config/save", params, nil); err != nil {
		return fmt.Errorf("cannot save Home Assistant dashboard config %q: %w", urlPath, err)
	}
	return nil
}

// DeleteDashboardConfig deletes a dashboard's saved Lovelace config via
// lovelace/config/delete. A missing config is not an error.
func (c *Client) DeleteDashboardConfig(ctx context.Context, urlPath string) error {
	err := c.WSCommand(ctx, "lovelace/config/delete", map[string]any{"url_path": urlPath}, nil)
	if err == nil || isConfigNotFoundError(err) || errors.Is(err, ErrNotFound) {
		return nil
	}
	return fmt.Errorf("cannot delete Home Assistant dashboard config %q: %w", urlPath, err)
}

// ListLovelaceResources returns every resource from lovelace/resources/list.
// Home Assistant exposes this command in both storage and YAML resource modes;
// only storage mode supports create/update/delete.
func (c *Client) ListLovelaceResources(ctx context.Context) ([]LovelaceResourceEntry, error) {
	var resources []LovelaceResourceEntry
	if err := c.WSCommand(ctx, "lovelace/resources/list", nil, &resources); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant lovelace resources: %w", err)
	}
	return resources, nil
}

// CreateLovelaceResource creates a storage-mode Lovelace resource via
// lovelace/resources/create. Home Assistant expects the type in res_type and
// returns the generated resource id with the type under "type".
func (c *Client) CreateLovelaceResource(ctx context.Context, fields LovelaceResourceFields) (*LovelaceResourceEntry, error) {
	params := map[string]any{
		"res_type": fields.ResType,
		"url":      fields.URL,
	}
	var entry LovelaceResourceEntry
	if err := c.WSCommand(ctx, "lovelace/resources/create", params, &entry); err != nil {
		return nil, fmt.Errorf("cannot create Home Assistant lovelace resource %q: %w", fields.URL, err)
	}
	if entry.ID == "" {
		return nil, fmt.Errorf("cannot create Home Assistant lovelace resource %q: Home Assistant returned no resource_id", fields.URL)
	}
	return &entry, nil
}

// UpdateLovelaceResource updates a storage-mode Lovelace resource via
// lovelace/resources/update.
func (c *Client) UpdateLovelaceResource(ctx context.Context, resourceID string, fields LovelaceResourceFields) (*LovelaceResourceEntry, error) {
	params := map[string]any{
		"resource_id": resourceID,
		"res_type":    fields.ResType,
		"url":         fields.URL,
	}
	var entry LovelaceResourceEntry
	if err := c.WSCommand(ctx, "lovelace/resources/update", params, &entry); err != nil {
		return nil, fmt.Errorf("cannot update Home Assistant lovelace resource %s: %w", resourceID, err)
	}
	return &entry, nil
}

// DeleteLovelaceResource deletes a storage-mode Lovelace resource via
// lovelace/resources/delete. A missing resource is not an error.
func (c *Client) DeleteLovelaceResource(ctx context.Context, resourceID string) error {
	err := c.WSCommand(ctx, "lovelace/resources/delete", map[string]any{"resource_id": resourceID}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	return fmt.Errorf("cannot delete Home Assistant lovelace resource %s: %w", resourceID, err)
}
