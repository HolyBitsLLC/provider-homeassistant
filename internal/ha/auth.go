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
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	loginFlowPath = "auth/login_flow"
	tokenPath     = "auth/token"

	// TokenTypeLongLivedAccessToken is the Home Assistant refresh token type
	// for long-lived access tokens.
	TokenTypeLongLivedAccessToken = "long_lived_access_token"

	maxLoginFlowSteps = 20
)

// AuthSession is the result of exchanging an authorization code for tokens.
// RefreshToken is a short-lived session token created for the password login;
// AccessToken is used for WebSocket commands as the target user.
type AuthSession struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
	TokenType    string
}

// RefreshToken is a Home Assistant refresh token metadata entry. It never
// contains the token value itself.
type RefreshToken struct {
	ID               string
	ClientID         string
	ClientName       string
	Type             string
	CreatedAt        time.Time
	AuthProviderType *string
}

// UnmarshalJSON accepts Home Assistant's current refresh token metadata shape,
// where created_at is an ISO 8601 string, as well as numeric Unix timestamps
// used by older versions and tests.
func (t *RefreshToken) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID               string          `json:"id"`
		ClientID         string          `json:"client_id"`
		ClientName       string          `json:"client_name"`
		Type             string          `json:"type"`
		CreatedAt        json.RawMessage `json:"created_at"`
		AuthProviderType *string         `json:"auth_provider_type"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	t.ID = raw.ID
	t.ClientID = raw.ClientID
	t.ClientName = raw.ClientName
	t.Type = raw.Type
	t.AuthProviderType = raw.AuthProviderType
	t.CreatedAt = time.Time{}
	if len(raw.CreatedAt) == 0 || string(raw.CreatedAt) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(raw.CreatedAt, &s); err == nil {
		if parsed, err := time.Parse(time.RFC3339Nano, s); err == nil {
			t.CreatedAt = parsed
		}
		return nil
	}
	var f float64
	if err := json.Unmarshal(raw.CreatedAt, &f); err == nil {
		sec := int64(f)
		nsec := int64((f - float64(sec)) * float64(time.Second))
		t.CreatedAt = time.Unix(sec, nsec).UTC()
	}
	return nil
}

type loginFlowResult struct {
	Type       string            `json:"type"`
	FlowID     string            `json:"flow_id"`
	StepID     string            `json:"step_id"`
	Errors     map[string]string `json:"errors"`
	Reason     string            `json:"reason"`
	Result     json.RawMessage   `json:"result"`
	DataSchema []FormField       `json:"data_schema"`
}

// ClientID returns the IndieAuth client_id derived from the provider base URL,
// normalized with a trailing slash. It is also used as the redirect_uri.
func (c *Client) ClientID() string {
	return strings.TrimRight(c.base.String(), "/") + "/"
}

func (c *Client) authURL(path string) string {
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + "/" + strings.TrimLeft(path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// doAuthRequest performs an unauthenticated root-level request against Home
// Assistant (for example /auth/login_flow rather than /api/...).
func (c *Client) doAuthRequest(ctx context.Context, method, path, contentType string, body []byte, out any) error {
	var reqBody io.Reader
	if body != nil {
		reqBody = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.authURL(path), reqBody)
	if err != nil {
		return fmt.Errorf("cannot create home assistant auth request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" && body != nil {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("home assistant auth request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("cannot read home assistant auth response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &HTTPError{StatusCode: resp.StatusCode, Message: extractErrorMessage(data, resp.Status)}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("cannot decode home assistant auth response: %w", err)
	}
	return nil
}

func (c *Client) doAuthJSON(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("cannot encode home assistant auth request: %w", err)
		}
		payload = b
	}
	return c.doAuthRequest(ctx, method, path, "application/json", payload, out)
}

func (c *Client) doAuthForm(ctx context.Context, method, path string, form url.Values, out any) error {
	return c.doAuthRequest(ctx, method, path, "application/x-www-form-urlencoded", []byte(form.Encode()), out)
}

// abortLoginFlow cancels an in-progress login flow. Failures are ignored.
func (c *Client) abortLoginFlow(ctx context.Context, flowID string) {
	if flowID == "" {
		return
	}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortFlowTimeout)
	defer cancel()
	_ = c.doAuthJSON(actx, http.MethodDelete, loginFlowPath+"/"+url.PathEscape(flowID), nil, nil)
}

// PasswordLogin authenticates as a Home Assistant user through the
// username/password login flow and exchanges the authorization code for an
// access token. The password is never included in errors. Additional login
// steps that require fields other than username and password (for example MFA
// codes) are not supported and return a clear error.
func (c *Client) PasswordLogin(ctx context.Context, username, password string) (*AuthSession, error) {
	if strings.TrimSpace(username) == "" {
		return nil, fmt.Errorf("home assistant login: username is required")
	}
	clientID := c.ClientID()
	flowName := "Home Assistant login"

	var res loginFlowResult
	err := c.doAuthJSON(ctx, http.MethodPost, loginFlowPath, map[string]any{
		"client_id":    clientID,
		"handler":      []any{"homeassistant", nil},
		"redirect_uri": clientID,
	}, &res)
	if err != nil {
		return nil, fmt.Errorf("starting %s: %w", flowName, err)
	}

	submitted := false
	for i := 0; i < maxLoginFlowSteps; i++ {
		switch res.Type {
		case "create_entry":
			var code string
			if len(res.Result) > 0 && string(res.Result) != "null" {
				_ = json.Unmarshal(res.Result, &code)
			}
			if code == "" {
				return nil, fmt.Errorf("%s completed without an authorization code", flowName)
			}
			return c.exchangeAuthCode(ctx, clientID, code)

		case "abort":
			return nil, &FlowAbortedError{Flow: flowName, Reason: res.Reason}

		case "form":
			if len(res.Errors) > 0 {
				c.abortLoginFlow(ctx, res.FlowID)
				return nil, &FlowFormError{Flow: flowName, StepID: res.StepID, Errors: res.Errors}
			}
			if res.FlowID == "" {
				return nil, fmt.Errorf("%s returned step %q without a flow_id", flowName, res.StepID)
			}
			if !loginFormAcceptsCredentials(res) {
				c.abortLoginFlow(ctx, res.FlowID)
				return nil, fmt.Errorf("%s requires additional authentication step %q, which is not supported (for example MFA)", flowName, res.StepID)
			}
			if submitted && res.StepID == "init" {
				c.abortLoginFlow(ctx, res.FlowID)
				return nil, fmt.Errorf("%s repeated step %q", flowName, res.StepID)
			}
			submitted = true
			step := map[string]any{
				"client_id": clientID,
				"username":  username,
				"password":  password,
			}
			flowID := res.FlowID
			res = loginFlowResult{}
			if err := c.doAuthJSON(ctx, http.MethodPost, loginFlowPath+"/"+url.PathEscape(flowID), step, &res); err != nil {
				c.abortLoginFlow(ctx, flowID)
				return nil, fmt.Errorf("submitting step of %s: %w", flowName, err)
			}

		default:
			c.abortLoginFlow(ctx, res.FlowID)
			return nil, &FlowUnsupportedError{Flow: flowName, Type: res.Type, StepID: res.StepID}
		}
	}
	return nil, fmt.Errorf("%s did not finish after %d steps", flowName, maxLoginFlowSteps)
}

func loginFormAcceptsCredentials(res loginFlowResult) bool {
	if len(res.DataSchema) == 0 {
		// Home Assistant's password provider uses the "init" step. Most
		// versions include data_schema; accept a schema-less init form.
		return res.StepID == "init"
	}
	hasUsername, hasPassword := false, false
	for _, f := range res.DataSchema {
		switch f.Name {
		case "username":
			hasUsername = true
		case "password":
			hasPassword = true
		}
	}
	return hasUsername && hasPassword
}

func (c *Client) exchangeAuthCode(ctx context.Context, clientID, code string) (*AuthSession, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", clientID)

	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		TokenType    string `json:"token_type"`
	}
	if err := c.doAuthForm(ctx, http.MethodPost, tokenPath, form, &out); err != nil {
		return nil, fmt.Errorf("exchanging Home Assistant authorization code: %w", err)
	}
	if out.AccessToken == "" {
		return nil, fmt.Errorf("exchanging Home Assistant authorization code: response contained no access_token")
	}
	return &AuthSession{
		AccessToken:  out.AccessToken,
		RefreshToken: out.RefreshToken,
		ExpiresIn:    out.ExpiresIn,
		TokenType:    out.TokenType,
	}, nil
}

// CreateLongLivedAccessToken asks Home Assistant to mint a long-lived access
// token for the user authenticated by accessToken. The returned token is a
// secret; callers must write it only to a connection Secret and never log it
// or place it in status or errors.
func (c *Client) CreateLongLivedAccessToken(ctx context.Context, accessToken string, lifespanDays int, clientName string) (string, error) {
	if lifespanDays <= 0 {
		return "", fmt.Errorf("long-lived access token lifespan must be positive")
	}
	var token string
	err := c.WSCommandWithToken(ctx, accessToken, "auth/long_lived_access_token", map[string]any{
		"lifespan":    lifespanDays,
		"client_name": clientName,
	}, &token)
	if err != nil {
		return "", fmt.Errorf("cannot create long-lived access token: %w", err)
	}
	if token == "" {
		return "", fmt.Errorf("cannot create long-lived access token: Home Assistant returned an empty token")
	}
	return token, nil
}

// ListRefreshTokens returns metadata for all refresh tokens of the user
// authenticated by accessToken. Token values are never returned by Home
// Assistant and are not present in the result.
func (c *Client) ListRefreshTokens(ctx context.Context, accessToken string) ([]RefreshToken, error) {
	var tokens []RefreshToken
	if err := c.WSCommandWithToken(ctx, accessToken, "auth/refresh_tokens", nil, &tokens); err != nil {
		return nil, fmt.Errorf("cannot list Home Assistant refresh tokens: %w", err)
	}
	return tokens, nil
}

// DeleteRefreshToken revokes one refresh token of the user authenticated by
// accessToken. A token that is already gone is not an error.
func (c *Client) DeleteRefreshToken(ctx context.Context, accessToken, refreshTokenID string) error {
	if refreshTokenID == "" {
		return nil
	}
	err := c.WSCommandWithToken(ctx, accessToken, "auth/delete_refresh_token", map[string]any{
		"refresh_token_id": refreshTokenID,
	}, nil)
	if err == nil {
		return nil
	}
	var wsErr *WSError
	if errors.As(err, &wsErr) && wsErr.Code == "invalid_token_id" {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return fmt.Errorf("cannot delete Home Assistant refresh token %s: %w", refreshTokenID, err)
}

// RevokeSession revokes a refresh token (and all access tokens issued from
// it) using the unauthenticated /auth/revoke endpoint. It is used to clean up
// the temporary session created by PasswordLogin. The token value is never
// included in returned errors.
func (c *Client) RevokeSession(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	form := url.Values{}
	form.Set("token", refreshToken)
	if err := c.doAuthForm(ctx, http.MethodPost, "auth/revoke", form, nil); err != nil {
		return fmt.Errorf("cannot revoke temporary Home Assistant session token: %w", err)
	}
	return nil
}
