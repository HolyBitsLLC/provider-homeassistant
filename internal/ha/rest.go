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
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

const maxResponseBytes = 16 << 20

func (c *Client) doREST(ctx context.Context, method, path string, query url.Values, body, out any) error {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("cannot encode request body: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.apiURL(path, query), reqBody)
	if err != nil {
		return fmt.Errorf("cannot create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("home assistant REST request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("cannot read home assistant REST response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &HTTPError{StatusCode: resp.StatusCode, Message: extractErrorMessage(data, resp.Status)}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("cannot decode home assistant REST response: %w", err)
	}
	return nil
}

// extractErrorMessage pulls a human-readable message out of a Home Assistant
// error response. It never includes request data.
func extractErrorMessage(data []byte, fallback string) string {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return sanitizeMessage(fallback)
	}
	var payload struct {
		Message          string          `json:"message"`
		Error            json.RawMessage `json:"error"`
		ErrorDescription string          `json:"error_description"`
		Errors           json.RawMessage `json:"errors"`
		Code             string          `json:"code"`
	}
	if err := json.Unmarshal(trimmed, &payload); err == nil {
		if message := strings.TrimSpace(payload.Message); message != "" {
			return sanitizeMessage(message)
		}
		if len(payload.Errors) > 0 && string(payload.Errors) != "null" {
			var fieldErrs map[string]any
			if err := json.Unmarshal(payload.Errors, &fieldErrs); err == nil && len(fieldErrs) > 0 {
				keys := make([]string, 0, len(fieldErrs))
				for k := range fieldErrs {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				var parts []string
				for _, k := range keys {
					parts = append(parts, fmt.Sprintf("%s: %v", k, fieldErrs[k]))
				}
				return sanitizeMessage(strings.Join(parts, ", "))
			}
			return sanitizeMessage(string(payload.Errors))
		}
		if len(payload.Error) > 0 && string(payload.Error) != "null" {
			var errObj struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			}
			if err := json.Unmarshal(payload.Error, &errObj); err == nil && errObj.Message != "" {
				if errObj.Code != "" {
					return sanitizeMessage(errObj.Code + ": " + errObj.Message)
				}
				return sanitizeMessage(errObj.Message)
			}
			var errText string
			if err := json.Unmarshal(payload.Error, &errText); err == nil && errText != "" {
				if desc := strings.TrimSpace(payload.ErrorDescription); desc != "" {
					return sanitizeMessage(errText + ": " + desc)
				}
				return sanitizeMessage(errText)
			}
			if desc := strings.TrimSpace(payload.ErrorDescription); desc != "" {
				return sanitizeMessage(desc)
			}
			return sanitizeMessage(strings.Trim(string(payload.Error), `"`))
		}
		if payload.Code != "" {
			return sanitizeMessage(payload.Code)
		}
	}
	// Plain text response body (e.g. "Invalid handler specified").
	return sanitizeMessage(string(trimmed))
}

func sanitizeMessage(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if len(s) > 512 {
		s = s[:512] + "..."
	}
	return s
}
