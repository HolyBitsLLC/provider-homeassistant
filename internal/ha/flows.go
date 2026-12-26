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
	"net/http"
	"net/url"
	"sort"
	"time"
)

const (
	configFlowPath   = "config/config_entries/flow"
	optionsFlowPath  = "config/config_entries/options/flow"
	subentryFlowPath = "config/config_entries/subentries/flow"

	maxFlowSteps         = 100
	maxProgressPolls     = 150
	progressPollInterval = 200 * time.Millisecond
	abortFlowTimeout     = 5 * time.Second
)

// FieldDescription is a field's description in an options form. Home
// Assistant places the current option value in suggested_value.
type FieldDescription struct {
	SuggestedValue json.RawMessage `json:"suggested_value"`
}

// FormField is one field of a flow's data_schema.
type FormField struct {
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Required    bool              `json:"required"`
	Default     json.RawMessage   `json:"default"`
	Description *FieldDescription `json:"description,omitempty"`
	Schema      []FormField       `json:"schema,omitempty"`
}

// OptionsForm is the first form shown by an options flow, with the values it
// currently suggests for each field.
type OptionsForm struct {
	FlowID  string
	StepID  string
	Fields  []FormField
	Current map[string]any
}

type menuOptions []string

func (m *menuOptions) UnmarshalJSON(data []byte) error {
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*m = list
		return nil
	}
	var labels map[string]json.RawMessage
	if err := json.Unmarshal(data, &labels); err != nil {
		return fmt.Errorf("menu_options must be a list or an object: %w", err)
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	*m = keys
	return nil
}

type flowResult struct {
	Type        string            `json:"type"`
	FlowID      string            `json:"flow_id"`
	StepID      string            `json:"step_id"`
	Errors      map[string]string `json:"errors"`
	Reason      string            `json:"reason"`
	Title       string            `json:"title"`
	EntryID     string            `json:"entry_id"`
	Result      json.RawMessage   `json:"result"`
	MenuOptions menuOptions       `json:"menu_options"`
	DataSchema  []FormField       `json:"data_schema"`
	UniqueID    *string           `json:"unique_id"`
}

// RunConfigFlow runs a Home Assistant config flow for handler (an integration
// domain) and returns the created config entry_id. steps maps a flow step_id
// to the form fields submitted for that step; a menu step is answered with
// {"next_step_id": "..."}. The flow is aborted on any failure. Error messages
// never include submitted field values.
func (c *Client) RunConfigFlow(ctx context.Context, domain string, steps map[string]map[string]any) (string, error) {
	name := fmt.Sprintf("config flow for %s", domain)
	var res flowResult
	if err := c.doREST(ctx, http.MethodPost, configFlowPath, nil, map[string]any{"handler": domain}, &res); err != nil {
		return "", fmt.Errorf("starting %s: %w", name, err)
	}

	submitted := map[string]bool{}
	for i := 0; i < maxFlowSteps; i++ {
		switch res.Type {
		case "create_entry":
			entryID := entryIDFromCreateEntry(res)
			if entryID == "" {
				return "", fmt.Errorf("%s created an entry without entry_id", name)
			}
			return entryID, nil

		case "abort":
			return "", &FlowAbortedError{Flow: name, Reason: res.Reason}

		case "form", "menu":
			if len(res.Errors) > 0 {
				c.abortFlow(ctx, configFlowPath, res.FlowID)
				return "", &FlowFormError{Flow: name, StepID: res.StepID, Errors: res.Errors}
			}
			if res.FlowID == "" {
				return "", fmt.Errorf("%s returned step %q without a flow_id", name, res.StepID)
			}
			if submitted[res.StepID] {
				c.abortFlow(ctx, configFlowPath, res.FlowID)
				return "", &FlowStepMissingError{Flow: name, StepID: res.StepID, Repeated: true}
			}
			data, ok := steps[res.StepID]
			if !ok {
				c.abortFlow(ctx, configFlowPath, res.FlowID)
				return "", &FlowStepMissingError{
					Flow:           name,
					StepID:         res.StepID,
					Provided:       sortedKeys(steps),
					MenuOptions:    res.MenuOptions,
					RequiredFields: requiredFieldNames(res.DataSchema),
				}
			}
			if res.Type == "menu" {
				if err := validateMenuAnswer(name, res, data); err != nil {
					c.abortFlow(ctx, configFlowPath, res.FlowID)
					return "", err
				}
			}
			submitted[res.StepID] = true
			if data == nil {
				data = map[string]any{}
			}
			flowID, stepID := res.FlowID, res.StepID
			res = flowResult{}
			if err := c.doREST(ctx, http.MethodPost, configFlowPath+"/"+url.PathEscape(flowID), nil, data, &res); err != nil {
				c.abortFlow(ctx, configFlowPath, flowID)
				return "", fmt.Errorf("submitting step %q of %s: %w", stepID, name, err)
			}

		case "progress":
			if res.FlowID == "" {
				return "", fmt.Errorf("%s returned progress without a flow_id", name)
			}
			next, err := c.pollFlow(ctx, configFlowPath, res.FlowID)
			if err != nil {
				c.abortFlow(ctx, configFlowPath, res.FlowID)
				return "", fmt.Errorf("waiting for %s progress: %w", name, err)
			}
			res = next

		default:
			c.abortFlow(ctx, configFlowPath, res.FlowID)
			return "", &FlowUnsupportedError{Flow: name, Type: res.Type, StepID: res.StepID}
		}
	}
	return "", fmt.Errorf("%s did not finish after %d steps", name, maxFlowSteps)
}

func validateMenuAnswer(flow string, res flowResult, data map[string]any) error {
	var extra []string
	for k := range data {
		if k != "next_step_id" {
			extra = append(extra, k)
		}
	}
	choice, ok := data["next_step_id"].(string)
	if len(extra) > 0 {
		sort.Strings(extra)
		return fmt.Errorf("%s showed menu %q, which only accepts next_step_id, but the step also has %s", flow, res.StepID, formatList(extra))
	}
	if !ok || choice == "" {
		return fmt.Errorf("%s showed menu %q, but the step has no next_step_id; menu options: %s", flow, res.StepID, formatList(res.MenuOptions))
	}
	if len(res.MenuOptions) > 0 {
		found := false
		for _, opt := range res.MenuOptions {
			if opt == choice {
				found = true
				break
			}
		}
		if !found {
			// The choice is not echoed because it may come from a sensitive step.
			return fmt.Errorf("%s showed menu %q, but the step's next_step_id is not one of its options: %s", flow, res.StepID, formatList(res.MenuOptions))
		}
	}
	return nil
}

func entryIDFromCreateEntry(res flowResult) string {
	if len(res.Result) > 0 && string(res.Result) != "null" {
		var entry struct {
			EntryID string `json:"entry_id"`
			ID      string `json:"id"`
		}
		if err := json.Unmarshal(res.Result, &entry); err == nil {
			if entry.EntryID != "" {
				return entry.EntryID
			}
			if entry.ID != "" {
				return entry.ID
			}
		}
	}
	return res.EntryID
}

// ReadOptionsForm starts the options flow of entryID, reads its first form
// (including the current suggested values), aborts the flow without changing
// anything, and returns the form. A menu as the first step is unsupported.
func (c *Client) ReadOptionsForm(ctx context.Context, entryID string) (*OptionsForm, error) {
	name := fmt.Sprintf("options flow for config entry %s", entryID)
	var res flowResult
	if err := c.doREST(ctx, http.MethodPost, optionsFlowPath, nil, map[string]any{"handler": entryID}, &res); err != nil {
		return nil, fmt.Errorf("starting %s: %w", name, err)
	}

	for i := 0; i < maxFlowSteps; i++ {
		switch res.Type {
		case "form":
			if len(res.Errors) > 0 {
				c.abortFlow(ctx, optionsFlowPath, res.FlowID)
				return nil, &FlowFormError{Flow: name, StepID: res.StepID, Errors: res.Errors}
			}
			form := &OptionsForm{
				FlowID:  res.FlowID,
				StepID:  res.StepID,
				Fields:  res.DataSchema,
				Current: CurrentValues(res.DataSchema),
			}
			// Reading must never apply options: abort the flow before returning.
			c.abortFlow(ctx, optionsFlowPath, res.FlowID)
			return form, nil

		case "menu":
			c.abortFlow(ctx, optionsFlowPath, res.FlowID)
			return nil, fmt.Errorf("%w: %s showed menu step %q", ErrOptionsMenuUnsupported, name, res.StepID)

		case "abort":
			return nil, &FlowAbortedError{Flow: name, Reason: res.Reason}

		case "create_entry":
			return nil, fmt.Errorf("%s ended without showing a form", name)

		case "progress":
			if res.FlowID == "" {
				return nil, fmt.Errorf("%s returned progress without a flow_id", name)
			}
			next, err := c.pollFlow(ctx, optionsFlowPath, res.FlowID)
			if err != nil {
				c.abortFlow(ctx, optionsFlowPath, res.FlowID)
				return nil, fmt.Errorf("waiting for %s progress: %w", name, err)
			}
			res = next

		default:
			c.abortFlow(ctx, optionsFlowPath, res.FlowID)
			return nil, &FlowUnsupportedError{Flow: name, Type: res.Type, StepID: res.StepID}
		}
	}
	return nil, fmt.Errorf("%s did not finish after %d steps", name, maxFlowSteps)
}

// RunOptionsFlow runs the options flow of entryID, answering every form with
// its current suggested values overlaid with the fields provided for that
// step_id. Fields set to nil remove that option. It returns nil once Home
// Assistant reports create_entry. The flow is aborted on any failure.
func (c *Client) RunOptionsFlow(ctx context.Context, entryID string, steps map[string]map[string]any) error {
	name := fmt.Sprintf("options flow for config entry %s", entryID)
	var res flowResult
	if err := c.doREST(ctx, http.MethodPost, optionsFlowPath, nil, map[string]any{"handler": entryID}, &res); err != nil {
		return fmt.Errorf("starting %s: %w", name, err)
	}

	seen := map[string]bool{}
	for i := 0; i < maxFlowSteps; i++ {
		switch res.Type {
		case "create_entry":
			var notShown []string
			for id := range steps {
				if !seen[id] {
					notShown = append(notShown, id)
				}
			}
			if len(notShown) > 0 {
				sort.Strings(notShown)
				shown := make([]string, 0, len(seen))
				for id := range seen {
					shown = append(shown, id)
				}
				sort.Strings(shown)
				return fmt.Errorf("%s ended without showing step %s, so its fields were not set (shown steps: %s)", name, formatList(notShown), formatList(shown))
			}
			return nil

		case "abort":
			return &FlowAbortedError{Flow: name, Reason: res.Reason}

		case "menu":
			c.abortFlow(ctx, optionsFlowPath, res.FlowID)
			return fmt.Errorf("%w: %s showed menu step %q", ErrOptionsMenuUnsupported, name, res.StepID)

		case "form":
			if len(res.Errors) > 0 {
				c.abortFlow(ctx, optionsFlowPath, res.FlowID)
				return &FlowFormError{Flow: name, StepID: res.StepID, Errors: res.Errors}
			}
			if res.FlowID == "" {
				return fmt.Errorf("%s returned step %q without a flow_id", name, res.StepID)
			}
			if seen[res.StepID] {
				c.abortFlow(ctx, optionsFlowPath, res.FlowID)
				return fmt.Errorf("%s asked for step %q a second time", name, res.StepID)
			}
			seen[res.StepID] = true

			provided, hasStep := steps[res.StepID]
			answer := CurrentValues(res.DataSchema)
			if hasStep {
				answer = overlayValues(res.DataSchema, answer, provided)
			}
			flowID, stepID := res.FlowID, res.StepID
			res = flowResult{}
			if err := c.doREST(ctx, http.MethodPost, optionsFlowPath+"/"+url.PathEscape(flowID), nil, answer, &res); err != nil {
				c.abortFlow(ctx, optionsFlowPath, flowID)
				return fmt.Errorf("submitting step %q of %s: %w", stepID, name, err)
			}

		case "progress":
			if res.FlowID == "" {
				return fmt.Errorf("%s returned progress without a flow_id", name)
			}
			next, err := c.pollFlow(ctx, optionsFlowPath, res.FlowID)
			if err != nil {
				c.abortFlow(ctx, optionsFlowPath, res.FlowID)
				return fmt.Errorf("waiting for %s progress: %w", name, err)
			}
			res = next

		default:
			c.abortFlow(ctx, optionsFlowPath, res.FlowID)
			return &FlowUnsupportedError{Flow: name, Type: res.Type, StepID: res.StepID}
		}
	}
	return fmt.Errorf("%s did not finish after %d steps", name, maxFlowSteps)
}

func (c *Client) pollFlow(ctx context.Context, path, flowID string) (flowResult, error) {
	var res flowResult
	for i := 0; i < maxProgressPolls; i++ {
		res = flowResult{}
		err := c.doREST(ctx, http.MethodGet, path+"/"+url.PathEscape(flowID), nil, nil, &res)
		if err != nil {
			return res, err
		}
		if res.Type != "progress" {
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(progressPollInterval):
		}
	}
	return res, fmt.Errorf("flow %s is still in progress", flowID)
}

// abortFlow cancels an in-progress flow. Failures are ignored: the primary
// error is more useful, and Home Assistant expires abandoned flows itself.
func (c *Client) abortFlow(ctx context.Context, path, flowID string) {
	if flowID == "" {
		return
	}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortFlowTimeout)
	defer cancel()
	_ = c.doREST(actx, http.MethodDelete, path+"/"+url.PathEscape(flowID), nil, nil, nil)
}

// CurrentValues returns the value each field of a form currently shows, as
// Home Assistant fills the form: description.suggested_value, else default.
// Fields without either, or with a null value, are omitted. Expandable
// sections become nested objects.
func CurrentValues(fields []FormField) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		if f.Type == "expandable" {
			sub := CurrentValues(f.Schema)
			if len(sub) > 0 {
				out[f.Name] = sub
			}
			continue
		}
		if f.Description != nil {
			if v, ok := DecodeJSONValue(f.Description.SuggestedValue); ok {
				out[f.Name] = v
				continue
			}
		}
		if v, ok := DecodeJSONValue(f.Default); ok {
			out[f.Name] = v
		}
	}
	return out
}

// overlayValues returns current with the fields of provided replacing it. A
// nil value removes the field (unsets an optional option); expandable sections
// are merged field by field.
func overlayValues(fields []FormField, current, provided map[string]any) map[string]any {
	out := make(map[string]any, len(current)+len(provided))
	for k, v := range current {
		out[k] = v
	}
	for k, v := range provided {
		if v == nil {
			delete(out, k)
			continue
		}
		var field *FormField
		for i := range fields {
			if fields[i].Name == k {
				field = &fields[i]
				break
			}
		}
		if field != nil && field.Type == "expandable" {
			if sub, ok := v.(map[string]any); ok {
				cur, _ := out[k].(map[string]any)
				out[k] = overlayValues(field.Schema, cur, sub)
				continue
			}
		}
		if nested, ok := v.(map[string]any); ok {
			if cur, ok := out[k].(map[string]any); ok {
				merged := make(map[string]any, len(cur)+len(nested))
				for ck, cv := range cur {
					merged[ck] = cv
				}
				for nk, nv := range nested {
					if nv == nil {
						delete(merged, nk)
					} else {
						merged[nk] = nv
					}
				}
				out[k] = merged
				continue
			}
		}
		out[k] = v
	}
	return out
}

// FindField returns the named top-level field of a form.
func FindField(fields []FormField, name string) (FormField, bool) {
	for _, f := range fields {
		if f.Name == name {
			return f, true
		}
	}
	return FormField{}, false
}

func requiredFieldNames(fields []FormField) []string {
	var out []string
	for _, f := range fields {
		if f.Type == "expandable" {
			out = append(out, requiredFieldNames(f.Schema)...)
			continue
		}
		if f.Required && len(f.Default) == 0 {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

func sortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
