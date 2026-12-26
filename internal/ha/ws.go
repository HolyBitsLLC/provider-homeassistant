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

	"github.com/coder/websocket"
)

const (
	wsMaxMessageBytes = 64 << 20 // Home Assistant list responses can be large.
	wsCommandID       = 1
)

// WSCommand opens a WebSocket connection to Home Assistant, performs the auth
// handshake, sends one command, waits for its matching result, and closes the
// connection. params is copied; nil params sends only id and type.
func (c *Client) WSCommand(ctx context.Context, commandType string, params map[string]any, result any) error {
	return c.WSCommandWithToken(ctx, c.cfg.Token, commandType, params, result)
}

// WSCommandWithToken opens a WebSocket connection to Home Assistant,
// authenticates with the supplied access token, sends one command, waits for
// its matching result, and closes the connection. The token is never included
// in returned errors.
func (c *Client) WSCommandWithToken(ctx context.Context, accessToken, commandType string, params map[string]any, result any) error {
	ctx, cancel := c.operationContext(ctx)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, c.wsURL(), &websocket.DialOptions{
		HTTPClient: c.wsClient,
	})
	if err != nil {
		return fmt.Errorf("cannot connect to home assistant websocket: %w", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")
	conn.SetReadLimit(wsMaxMessageBytes)

	if err := c.wsAuth(ctx, conn, accessToken); err != nil {
		return err
	}

	msg := make(map[string]any, len(params)+2)
	for k, v := range params {
		msg[k] = v
	}
	msg["id"] = wsCommandID
	msg["type"] = commandType

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("cannot encode home assistant websocket command %q: %w", commandType, err)
	}
	if err := conn.Write(ctx, websocket.MessageText, payload); err != nil {
		return fmt.Errorf("cannot send home assistant websocket command %q: %w", commandType, err)
	}

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("home assistant websocket command %q failed: %w", commandType, err)
		}
		if typ != websocket.MessageText {
			continue
		}
		var reply struct {
			ID      *int            `json:"id"`
			Type    string          `json:"type"`
			Success bool            `json:"success"`
			Result  json.RawMessage `json:"result"`
			Error   *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(data, &reply); err != nil {
			return fmt.Errorf("cannot decode home assistant websocket reply for %q: %w", commandType, err)
		}
		// Ignore events and messages for other ids; this client only sends one
		// command per connection.
		if reply.Type != "result" || reply.ID == nil || *reply.ID != wsCommandID {
			continue
		}
		if !reply.Success {
			wsErr := &WSError{Code: "unknown_error", Message: "command failed"}
			if reply.Error != nil {
				wsErr.Code = reply.Error.Code
				wsErr.Message = reply.Error.Message
			}
			return wsErr
		}
		if result != nil && len(reply.Result) > 0 && string(reply.Result) != "null" {
			if err := json.Unmarshal(reply.Result, result); err != nil {
				return fmt.Errorf("cannot decode result of home assistant websocket command %q: %w", commandType, err)
			}
		}
		return nil
	}
}

func (c *Client) wsAuth(ctx context.Context, conn *websocket.Conn, accessToken string) error {
	typ, data, err := conn.Read(ctx)
	if err != nil {
		return fmt.Errorf("cannot read home assistant websocket greeting: %w", err)
	}
	if typ != websocket.MessageText {
		return fmt.Errorf("unexpected home assistant websocket greeting type")
	}
	var greeting struct {
		Type      string `json:"type"`
		HAVersion string `json:"ha_version"`
	}
	if err := json.Unmarshal(data, &greeting); err != nil {
		return fmt.Errorf("cannot decode home assistant websocket greeting: %w", err)
	}
	if greeting.Type != "auth_required" {
		return fmt.Errorf("unexpected home assistant websocket greeting %q", greeting.Type)
	}

	auth, err := json.Marshal(map[string]string{
		"type":         "auth",
		"access_token": accessToken,
	})
	if err != nil {
		return fmt.Errorf("cannot encode home assistant websocket auth: %w", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, auth); err != nil {
		return fmt.Errorf("cannot send home assistant websocket auth: %w", err)
	}

	typ, data, err = conn.Read(ctx)
	if err != nil {
		return fmt.Errorf("cannot read home assistant websocket auth reply: %w", err)
	}
	if typ != websocket.MessageText {
		return fmt.Errorf("unexpected home assistant websocket auth reply type")
	}
	var reply struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return fmt.Errorf("cannot decode home assistant websocket auth reply: %w", err)
	}
	switch reply.Type {
	case "auth_ok":
		return nil
	case "auth_invalid":
		return fmt.Errorf("%w: websocket authentication rejected", ErrUnauthorized)
	default:
		return fmt.Errorf("unexpected home assistant websocket auth reply %q", reply.Type)
	}
}
