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

// ConfigSubentry is a subentry of a Home Assistant config entry as returned
// by config_entries/subentries/list.
type ConfigSubentry struct {
	SubentryID   string  `json:"subentry_id"`
	SubentryType string  `json:"subentry_type"`
	Title        string  `json:"title"`
	UniqueID     *string `json:"unique_id"`
}

// SubentryFlowOutcome is the non-secret result of a completed subentry flow.
type SubentryFlowOutcome struct {
	Title    string
	UniqueID *string
}

// ListConfigSubentries returns the subentries of a config entry.
func (c *Client) ListConfigSubentries(ctx context.Context, entryID string) ([]ConfigSubentry, error) {
	var subentries []ConfigSubentry
	if err := c.WSCommand(ctx, "config_entries/subentries/list", map[string]any{
		"entry_id": entryID,
	}, &subentries); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant config subentries for entry %s: %w", entryID, err)
	}
	return subentries, nil
}

// UpdateConfigSubentryTitle sets the title of a subentry.
func (c *Client) UpdateConfigSubentryTitle(ctx context.Context, entryID, subentryID, title string) error {
	if err := c.WSCommand(ctx, "config_entries/subentries/update", map[string]any{
		"entry_id":    entryID,
		"subentry_id": subentryID,
		"title":       title,
	}, nil); err != nil {
		return fmt.Errorf("cannot update Home Assistant subentry %s/%s title: %w", entryID, subentryID, err)
	}
	return nil
}

// DeleteConfigSubentry deletes a subentry. A missing subentry or entry is not
// an error.
func (c *Client) DeleteConfigSubentry(ctx context.Context, entryID, subentryID string) error {
	err := c.WSCommand(ctx, "config_entries/subentries/delete", map[string]any{
		"entry_id":    entryID,
		"subentry_id": subentryID,
	}, nil)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	var wsErr *WSError
	if errors.As(err, &wsErr) && wsErr.Code == "not_found" {
		return nil
	}
	return fmt.Errorf("cannot delete Home Assistant subentry %s/%s: %w", entryID, subentryID, err)
}

// RunSubentryFlow runs a Home Assistant subentry flow for
// (entryID, subentryType) and returns the outcome (title and optional unique
// id). steps maps a flow step_id to the form fields submitted for that step;
// a menu step is answered with {"next_step_id": "..."}. The flow is aborted on
// any failure. Error messages never include submitted field values.
func (c *Client) RunSubentryFlow(ctx context.Context, entryID, subentryType string, steps map[string]map[string]any) (SubentryFlowOutcome, error) {
	name := fmt.Sprintf("subentry flow for config entry %s (%s)", entryID, subentryType)
	var res flowResult
	if err := c.doREST(ctx, http.MethodPost, subentryFlowPath, nil, map[string]any{
		"handler": []string{entryID, subentryType},
	}, &res); err != nil {
		return SubentryFlowOutcome{}, fmt.Errorf("starting %s: %w", name, err)
	}

	submitted := map[string]bool{}
	for i := 0; i < maxFlowSteps; i++ {
		switch res.Type {
		case "create_entry":
			return SubentryFlowOutcome{Title: res.Title, UniqueID: res.UniqueID}, nil

		case "abort":
			return SubentryFlowOutcome{}, &FlowAbortedError{Flow: name, Reason: res.Reason}

		case "form", "menu":
			if len(res.Errors) > 0 {
				c.abortFlow(ctx, subentryFlowPath, res.FlowID)
				return SubentryFlowOutcome{}, &FlowFormError{Flow: name, StepID: res.StepID, Errors: res.Errors}
			}
			if res.FlowID == "" {
				return SubentryFlowOutcome{}, fmt.Errorf("%s returned step %q without a flow_id", name, res.StepID)
			}
			if submitted[res.StepID] {
				c.abortFlow(ctx, subentryFlowPath, res.FlowID)
				return SubentryFlowOutcome{}, &FlowStepMissingError{Flow: name, StepID: res.StepID, Repeated: true}
			}
			data, ok := steps[res.StepID]
			if !ok {
				c.abortFlow(ctx, subentryFlowPath, res.FlowID)
				return SubentryFlowOutcome{}, &FlowStepMissingError{
					Flow:           name,
					StepID:         res.StepID,
					Provided:       sortedKeys(steps),
					MenuOptions:    res.MenuOptions,
					RequiredFields: requiredFieldNames(res.DataSchema),
				}
			}
			if res.Type == "menu" {
				if err := validateMenuAnswer(name, res, data); err != nil {
					c.abortFlow(ctx, subentryFlowPath, res.FlowID)
					return SubentryFlowOutcome{}, err
				}
			}
			submitted[res.StepID] = true
			if data == nil {
				data = map[string]any{}
			}
			flowID, stepID := res.FlowID, res.StepID
			res = flowResult{}
			if err := c.doREST(ctx, http.MethodPost, subentryFlowPath+"/"+url.PathEscape(flowID), nil, data, &res); err != nil {
				c.abortFlow(ctx, subentryFlowPath, flowID)
				return SubentryFlowOutcome{}, fmt.Errorf("submitting step %q of %s: %w", stepID, name, err)
			}

		case "progress":
			if res.FlowID == "" {
				return SubentryFlowOutcome{}, fmt.Errorf("%s returned progress without a flow_id", name)
			}
			next, err := c.pollFlow(ctx, subentryFlowPath, res.FlowID)
			if err != nil {
				c.abortFlow(ctx, subentryFlowPath, res.FlowID)
				return SubentryFlowOutcome{}, fmt.Errorf("waiting for %s progress: %w", name, err)
			}
			res = next

		default:
			c.abortFlow(ctx, subentryFlowPath, res.FlowID)
			return SubentryFlowOutcome{}, &FlowUnsupportedError{Flow: name, Type: res.Type, StepID: res.StepID}
		}
	}
	return SubentryFlowOutcome{}, fmt.Errorf("%s did not finish after %d steps", name, maxFlowSteps)
}
