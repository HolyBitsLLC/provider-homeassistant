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
	"crypto/tls"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to one Home Assistant instance over REST and WebSocket. It is
// safe for concurrent use; each WebSocket command opens and closes its own
// connection.
type Client struct {
	cfg        Config
	base       *url.URL
	httpClient *http.Client
	wsClient   *http.Client
}

// NewClient creates a Client from cfg.
func NewClient(cfg Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, err
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: cfg.Insecure} //nolint:gosec // explicitly requested by provider credentials

	return &Client{
		cfg:        cfg,
		base:       u,
		httpClient: &http.Client{Timeout: cfg.Timeout, Transport: transport},
		wsClient:   &http.Client{Transport: transport},
	}, nil
}

// WithHTTPClient returns a client that uses the supplied HTTP client for REST
// and WebSocket dialing. It is intended for tests.
func NewClientWithHTTPClient(cfg Config, hc *http.Client) (*Client, error) {
	c, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}
	if hc != nil {
		c.httpClient = hc
		c.wsClient = hc
	}
	return c, nil
}

// Config returns a copy of the client's configuration. Callers must not log
// Config.Token.
func (c *Client) Config() Config { return c.cfg }

// apiURL builds an absolute REST URL under /api/. Callers pass path segments
// already escaped with url.PathEscape; RawPath is populated so characters such
// as spaces in config keys or IDs are encoded once rather than double-escaped.
func (c *Client) apiURL(path string, query url.Values) string {
	u := *c.base
	escaped := strings.TrimRight(u.EscapedPath(), "/") + "/api/" + strings.TrimLeft(path, "/")
	if decoded, err := url.PathUnescape(escaped); err == nil {
		u.Path = decoded
		u.RawPath = escaped
	} else {
		u.Path = strings.TrimRight(u.Path, "/") + "/api/" + strings.TrimLeft(path, "/")
		u.RawPath = ""
	}
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}
	return u.String()
}

// wsURL derives ws(s)://<host>/api/websocket from the configured url.
func (c *Client) wsURL() string {
	u := *c.base
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/websocket"
	return u.String()
}

func (c *Client) operationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := c.cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

// restTimeout returns the configured request timeout.
func (c *Client) timeout() time.Duration {
	if c.cfg.Timeout <= 0 {
		return DefaultTimeout
	}
	return c.cfg.Timeout
}
