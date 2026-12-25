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
	"errors"
	"fmt"
	"sort"
)

var (
	// ErrNotFound indicates the requested object does not exist (HTTP 404 or
	// WebSocket not_found).
	ErrNotFound = errors.New("not found")

	// ErrUnauthorized indicates Home Assistant rejected the token.
	ErrUnauthorized = errors.New("home assistant token invalid or expired")

	// ErrPreferredPipeline indicates Home Assistant refused to delete the
	// preferred Assist pipeline.
	ErrPreferredPipeline = errors.New("home assistant refuses to delete the preferred Assist pipeline")

	// ErrOptionsMenuUnsupported indicates an options flow starts with a menu.
	ErrOptionsMenuUnsupported = errors.New("menu-based options flows are not supported")
)

// HTTPError is a non-2xx REST response from Home Assistant.
type HTTPError struct {
	StatusCode int
	Message    string
}

// Error implements error.
func (e *HTTPError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("home assistant REST API returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("home assistant REST API returned HTTP %d: %s", e.StatusCode, e.Message)
}

// Is allows errors.Is(err, ErrNotFound) and errors.Is(err, ErrUnauthorized).
func (e *HTTPError) Is(target error) bool {
	if target == ErrNotFound && e.StatusCode == 404 {
		return true
	}
	if target == ErrUnauthorized && (e.StatusCode == 401 || e.StatusCode == 403) {
		return true
	}
	return false
}

// WSError is a WebSocket result with success=false.
type WSError struct {
	Code    string
	Message string
}

// Error implements error.
func (e *WSError) Error() string {
	return fmt.Sprintf("home assistant error %s: %s", e.Code, e.Message)
}

// Is allows errors.Is(err, ErrNotFound) for the WebSocket not_found code.
func (e *WSError) Is(target error) bool {
	return target == ErrNotFound && e.Code == "not_found"
}

// FlowAbortedError reports that a config or options flow ended in abort.
type FlowAbortedError struct {
	Flow   string
	Reason string
}

// Error implements error. The reason is HA's machine-readable abort reason.
func (e *FlowAbortedError) Error() string {
	reason := e.Reason
	if reason == "" {
		reason = "unknown"
	}
	return fmt.Sprintf("%s aborted: %s", e.Flow, reason)
}

// FlowFormError reports that Home Assistant rejected a step's fields. It only
// includes field names and machine-readable error codes, never submitted
// values.
type FlowFormError struct {
	Flow   string
	StepID string
	Errors map[string]string
}

// Error implements error.
func (e *FlowFormError) Error() string {
	return fmt.Sprintf("%s rejected step %q: %s", e.Flow, e.StepID, formatFieldErrors(e.Errors))
}

// FlowStepMissingError reports that a flow asked for a step the resource does
// not provide.
type FlowStepMissingError struct {
	Flow           string
	StepID         string
	Provided       []string
	Repeated       bool
	MenuOptions    []string
	RequiredFields []string
}

// Error implements error.
func (e *FlowStepMissingError) Error() string {
	if e.Repeated {
		return fmt.Sprintf("%s asked for step %q a second time", e.Flow, e.StepID)
	}
	msg := fmt.Sprintf("%s asked for step %q, but no fields were provided for it (provided steps: %s)", e.Flow, e.StepID, formatList(e.Provided))
	if len(e.MenuOptions) > 0 {
		msg += fmt.Sprintf("; menu options: %s (provide {\"next_step_id\": \"<option>\"})", formatList(e.MenuOptions))
	}
	if len(e.RequiredFields) > 0 {
		msg += fmt.Sprintf("; required fields: %s", formatList(e.RequiredFields))
	}
	return msg
}

// FlowUnsupportedError reports a flow result the driver does not handle.
type FlowUnsupportedError struct {
	Flow   string
	Type   string
	StepID string
}

// Error implements error.
func (e *FlowUnsupportedError) Error() string {
	return fmt.Sprintf("%s returned unsupported result %q (step %q)", e.Flow, e.Type, e.StepID)
}

func formatFieldErrors(errs map[string]string) string {
	if len(errs) == 0 {
		return "no field errors"
	}
	keys := make([]string, 0, len(errs))
	for k := range errs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += ", "
		}
		out += k + ": " + errs[k]
	}
	return out
}

func formatList(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	out := ""
	for i, item := range items {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%q", item)
	}
	return out
}
