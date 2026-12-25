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

// Package ha is a small Home Assistant REST and WebSocket API client used by
// provider-homeassistant. It implements only the API interactions the provider
// needs.
package ha

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// DefaultTimeout is used when credentials do not specify a timeout.
const DefaultTimeout = 30 * time.Second

// Config holds the connection settings parsed from ProviderConfig credentials.
// Token is never included in error messages or logs.
type Config struct {
	// URL is the Home Assistant base URL, e.g. https://ha.example.com.
	URL string
	// Token is a long-lived access token.
	Token string
	// Insecure disables TLS certificate verification.
	Insecure bool
	// Timeout bounds REST requests and WebSocket operations.
	Timeout time.Duration
}

type credentialsJSON struct {
	URL      string `json:"url"`
	Token    string `json:"token"`
	Insecure bool   `json:"insecure"`
	Timeout  string `json:"timeout"`
}

// ParseCredentials parses the JSON credentials blob stored in a ProviderConfig
// Secret or file. Expected keys are url, token, and optionally insecure and
// timeout. Errors never contain the token value.
func ParseCredentials(data []byte) (Config, error) {
	var raw credentialsJSON
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil {
		return Config{}, fmt.Errorf("cannot parse Home Assistant credentials JSON: %w", err)
	}

	rawURL := strings.TrimSpace(raw.URL)
	if rawURL == "" {
		return Config{}, fmt.Errorf("home assistant credentials: url is required")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return Config{}, fmt.Errorf("home assistant credentials: invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Config{}, fmt.Errorf("home assistant credentials: url must use http or https scheme")
	}
	if u.Host == "" {
		return Config{}, fmt.Errorf("home assistant credentials: url must include a host")
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""

	token := strings.TrimSpace(raw.Token)
	if token == "" {
		return Config{}, fmt.Errorf("home assistant credentials: token is required")
	}

	timeout := DefaultTimeout
	if strings.TrimSpace(raw.Timeout) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(raw.Timeout))
		if err != nil {
			return Config{}, fmt.Errorf("home assistant credentials: invalid timeout %q: %w", raw.Timeout, err)
		}
		if d <= 0 {
			return Config{}, fmt.Errorf("home assistant credentials: timeout must be positive")
		}
		timeout = d
	}

	return Config{
		URL:      u.String(),
		Token:    token,
		Insecure: raw.Insecure,
		Timeout:  timeout,
	}, nil
}

// Validate checks that a Config is usable.
func (c Config) Validate() error {
	if strings.TrimSpace(c.URL) == "" {
		return fmt.Errorf("home assistant config: url is required")
	}
	if strings.TrimSpace(c.Token) == "" {
		return fmt.Errorf("home assistant config: token is required")
	}
	return nil
}
