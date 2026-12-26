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

import "context"

const scheduleDomain = "schedule"

// ScheduleTimeRange is one time range in a Home Assistant schedule day.
// Home Assistant stores From and To as "HH:MM:SS" strings ("24:00:00" is
// allowed for To) and Data as a flat map of scalar values.
type ScheduleTimeRange struct {
	From string         `json:"from"`
	To   string         `json:"to"`
	Data map[string]any `json:"data,omitempty"`
}

// ScheduleEntry is an item of the Home Assistant schedule storage collection.
// Every weekday is present in Home Assistant responses (defaulting to []).
type ScheduleEntry struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Icon      *string             `json:"icon"`
	Monday    []ScheduleTimeRange `json:"monday"`
	Tuesday   []ScheduleTimeRange `json:"tuesday"`
	Wednesday []ScheduleTimeRange `json:"wednesday"`
	Thursday  []ScheduleTimeRange `json:"thursday"`
	Friday    []ScheduleTimeRange `json:"friday"`
	Saturday  []ScheduleTimeRange `json:"saturday"`
	Sunday    []ScheduleTimeRange `json:"sunday"`
}

// ScheduleFields are the writable fields of a schedule helper. All seven days
// are always sent (nil slices become []), so an update can clear a day.
type ScheduleFields struct {
	Name      string
	Icon      *string
	Monday    []ScheduleTimeRange
	Tuesday   []ScheduleTimeRange
	Wednesday []ScheduleTimeRange
	Thursday  []ScheduleTimeRange
	Friday    []ScheduleTimeRange
	Saturday  []ScheduleTimeRange
	Sunday    []ScheduleTimeRange
}

func scheduleRangesParams(ranges []ScheduleTimeRange) []map[string]any {
	out := make([]map[string]any, 0, len(ranges))
	for _, r := range ranges {
		item := map[string]any{
			"from": r.From,
			"to":   r.To,
		}
		if len(r.Data) > 0 {
			item["data"] = r.Data
		}
		out = append(out, item)
	}
	return out
}

func scheduleParams(f ScheduleFields) map[string]any {
	params := map[string]any{
		"name":      f.Name,
		"monday":    scheduleRangesParams(f.Monday),
		"tuesday":   scheduleRangesParams(f.Tuesday),
		"wednesday": scheduleRangesParams(f.Wednesday),
		"thursday":  scheduleRangesParams(f.Thursday),
		"friday":    scheduleRangesParams(f.Friday),
		"saturday":  scheduleRangesParams(f.Saturday),
		"sunday":    scheduleRangesParams(f.Sunday),
	}
	if f.Icon != nil {
		params["icon"] = *f.Icon
	}
	return params
}

// ListSchedules returns every schedule helper.
func (c *Client) ListSchedules(ctx context.Context) ([]ScheduleEntry, error) {
	var entries []ScheduleEntry
	if err := c.storageList(ctx, scheduleDomain, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// CreateSchedule creates a schedule helper and returns it including its
// generated id.
func (c *Client) CreateSchedule(ctx context.Context, f ScheduleFields) (*ScheduleEntry, error) {
	var entry ScheduleEntry
	if err := c.storageCreate(ctx, scheduleDomain, scheduleParams(f), &entry); err != nil {
		return nil, err
	}
	if err := requireStorageID(scheduleDomain, f.Name, entry.ID); err != nil {
		return nil, err
	}
	return &entry, nil
}

// UpdateSchedule updates the schedule helper with id and returns the stored
// item. All seven weekday lists are sent; a nil Icon clears it.
func (c *Client) UpdateSchedule(ctx context.Context, id string, f ScheduleFields) (*ScheduleEntry, error) {
	var entry ScheduleEntry
	if err := c.storageUpdate(ctx, scheduleDomain, id, scheduleParams(f), &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// DeleteSchedule deletes the schedule helper with id. A missing helper is not
// an error.
func (c *Client) DeleteSchedule(ctx context.Context, id string) error {
	return storageDelete(c, ctx, scheduleDomain, id, c.ListSchedules, func(e ScheduleEntry) string { return e.ID })
}
