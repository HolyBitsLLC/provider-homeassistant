package ha

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

const testUserPassword = "user-s3cret-password"

type authTestServer struct {
	*httptest.Server
	mu       sync.Mutex
	wsToken  string
	wsVerify func(token string, cmd map[string]any) wsReply
}

func newAuthTestServer(t *testing.T, rest http.HandlerFunc) (*authTestServer, *Client) {
	t.Helper()
	ats := &authTestServer{}
	ats.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/websocket" {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Errorf("websocket.Accept: %v", err)
				return
			}
			defer conn.CloseNow()
			ctx := r.Context()
			writeJSON(t, ctx, conn, map[string]any{"type": "auth_required", "ha_version": "2026.12.3"})
			auth := readJSON(t, ctx, conn)
			ats.mu.Lock()
			want := ats.wsToken
			fn := ats.wsVerify
			ats.mu.Unlock()
			token, _ := auth["access_token"].(string)
			if auth["type"] != "auth" || token == "" || (want != "" && token != want) {
				writeJSON(t, ctx, conn, map[string]any{"type": "auth_invalid", "message": "Invalid access token"})
				return
			}
			writeJSON(t, ctx, conn, map[string]any{"type": "auth_ok"})
			cmd := readJSON(t, ctx, conn)
			if fn == nil {
				writeJSON(t, ctx, conn, map[string]any{"id": cmd["id"], "type": "result", "success": false, "error": map[string]any{"code": "unknown_command", "message": "unknown"}})
				return
			}
			reply := fn(token, cmd)
			if reply.ErrCode != "" {
				writeJSON(t, ctx, conn, map[string]any{
					"id": cmd["id"], "type": "result", "success": false,
					"error": map[string]any{"code": reply.ErrCode, "message": reply.ErrMsg},
				})
				return
			}
			writeJSON(t, ctx, conn, map[string]any{"id": cmd["id"], "type": "result", "success": true, "result": reply.Result})
			return
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("auth REST request %s %s unexpectedly sent Authorization header", r.Method, r.URL.Path)
		}
		if rest != nil {
			rest(w, r)
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(ats.Close)
	cfg, err := ParseCredentials([]byte(`{"url":"` + ats.URL + `","token":"provider-admin-token","timeout":"3s"}`))
	if err != nil {
		t.Fatalf("ParseCredentials: %v", err)
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return ats, c
}

func TestPasswordLoginSuccess(t *testing.T) {
	var (
		mu           sync.Mutex
		loginBody    map[string]any
		stepBody     map[string]any
		tokenForm    url.Values
		revokeForm   url.Values
		abortCalled  bool
		startFlowErr string
	)
	var (
		ats *authTestServer
		c   *Client
	)
	ats, c = newAuthTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		clientID := ats.URL + "/"
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow":
			startFlowErr = r.Header.Get("Content-Type")
			if err := json.NewDecoder(r.Body).Decode(&loginBody); err != nil {
				t.Errorf("decode login flow start: %v", err)
			}
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "lf-1", "step_id": "init",
				"data_schema": []map[string]any{{"name": "username"}, {"name": "password"}},
				"errors":      map[string]string{},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow/lf-1":
			if err := json.NewDecoder(r.Body).Decode(&stepBody); err != nil {
				t.Errorf("decode login flow step: %v", err)
			}
			if stepBody["client_id"] != clientID {
				t.Errorf("step client_id = %v, want %v", stepBody["client_id"], clientID)
			}
			if stepBody["username"] != "hermes" || stepBody["password"] != testUserPassword {
				t.Errorf("step credentials = %v", stepBody)
			}
			writeREST(t, w, 200, map[string]any{
				"type": "create_entry", "flow_id": "lf-1", "result": "auth-code-123",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/auth/token":
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
				t.Errorf("token Content-Type = %q", ct)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			tokenForm = r.PostForm
			writeREST(t, w, 200, map[string]any{
				"access_token": "user-access-token", "refresh_token": "session-refresh-token",
				"expires_in": 1800, "token_type": "Bearer", "ha_auth_provider": "homeassistant",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/auth/revoke":
			_ = r.ParseForm()
			revokeForm = r.PostForm
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/auth/login_flow/"):
			abortCalled = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()

	if got := c.ClientID(); got != ats.URL+"/" {
		t.Fatalf("ClientID() = %q, want %q", got, ats.URL+"/")
	}
	sess, err := c.PasswordLogin(ctx, "hermes", testUserPassword)
	if err != nil {
		t.Fatalf("PasswordLogin() error: %v", err)
	}
	if sess.AccessToken != "user-access-token" || sess.RefreshToken != "session-refresh-token" || sess.ExpiresIn != 1800 {
		t.Errorf("session = %+v", sess)
	}

	mu.Lock()
	clientID := ats.URL + "/"
	if loginBody["client_id"] != clientID || loginBody["redirect_uri"] != clientID {
		t.Errorf("start login body client_id/redirect_uri = %v / %v, want %v", loginBody["client_id"], loginBody["redirect_uri"], clientID)
	}
	handler, ok := loginBody["handler"].([]any)
	if !ok || len(handler) != 2 || handler[0] != "homeassistant" || handler[1] != nil {
		t.Errorf("handler = %v, want [homeassistant null]", loginBody["handler"])
	}
	if tokenForm.Get("grant_type") != "authorization_code" || tokenForm.Get("code") != "auth-code-123" || tokenForm.Get("client_id") != clientID {
		t.Errorf("token form = %v", tokenForm)
	}
	if revokeCalled := revokeForm != nil; revokeCalled {
		t.Errorf("PasswordLogin should not revoke session itself")
	}
	if abortCalled {
		t.Errorf("successful login aborted flow")
	}
	mu.Unlock()

	if err := c.RevokeSession(ctx, sess.RefreshToken); err != nil {
		t.Fatalf("RevokeSession() error: %v", err)
	}
	mu.Lock()
	if revokeForm == nil || revokeForm.Get("token") != "session-refresh-token" {
		t.Errorf("revoke form = %v", revokeForm)
	}
	mu.Unlock()
	if startFlowErr == "" {
		t.Errorf("missing Content-Type on login flow request")
	}
}

func TestPasswordLoginErrorsAreSanitized(t *testing.T) {
	t.Run("wrong password", func(t *testing.T) {
		var abortCalled bool
		_, c := newAuthTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow":
				writeREST(t, w, 200, map[string]any{
					"type": "form", "flow_id": "lf-1", "step_id": "init",
					"data_schema": []map[string]any{{"name": "username"}, {"name": "password"}},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow/lf-1":
				writeREST(t, w, 200, map[string]any{
					"type": "form", "flow_id": "lf-1", "step_id": "init",
					"data_schema": []map[string]any{{"name": "username"}, {"name": "password"}},
					"errors":      map[string]string{"base": "invalid_auth"},
				})
			case r.Method == http.MethodDelete:
				abortCalled = true
				writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		_, err := c.PasswordLogin(context.Background(), "hermes", testUserPassword)
		if err == nil {
			t.Fatal("PasswordLogin() error = nil, want error")
		}
		var formErr *FlowFormError
		if !errors.As(err, &formErr) {
			t.Fatalf("error = %T %v, want *FlowFormError", err, err)
		}
		if !strings.Contains(err.Error(), "base: invalid_auth") {
			t.Errorf("error = %q, want invalid_auth field error", err)
		}
		if strings.Contains(err.Error(), testUserPassword) {
			t.Errorf("error leaked password: %v", err)
		}
		if !abortCalled {
			t.Errorf("failed login did not abort flow")
		}
	})

	t.Run("unsupported additional step", func(t *testing.T) {
		var abortCalled bool
		_, c := newAuthTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow":
				writeREST(t, w, 200, map[string]any{
					"type": "form", "flow_id": "lf-1", "step_id": "init",
					"data_schema": []map[string]any{{"name": "username"}, {"name": "password"}},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow/lf-1":
				writeREST(t, w, 200, map[string]any{
					"type": "form", "flow_id": "lf-2", "step_id": "mfa",
					"data_schema": []map[string]any{{"name": "code"}},
				})
			case r.Method == http.MethodDelete:
				abortCalled = true
				writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		_, err := c.PasswordLogin(context.Background(), "hermes", testUserPassword)
		if err == nil || !strings.Contains(err.Error(), "additional authentication step") {
			t.Fatalf("PasswordLogin() error = %v, want unsupported step", err)
		}
		if !abortCalled {
			t.Errorf("unsupported login step did not abort flow")
		}
	})

	t.Run("token exchange OAuth error", func(t *testing.T) {
		_, c := newAuthTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/auth/login_flow":
				writeREST(t, w, 200, map[string]any{
					"type": "form", "flow_id": "lf-1", "step_id": "init",
					"data_schema": []map[string]any{{"name": "username"}, {"name": "password"}},
				})
			case "/auth/login_flow/lf-1":
				writeREST(t, w, 200, map[string]any{"type": "create_entry", "flow_id": "lf-1", "result": "secret-code"})
			case "/auth/token":
				writeREST(t, w, http.StatusBadRequest, map[string]any{
					"error": "invalid_request", "error_description": "Invalid code",
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		_, err := c.PasswordLogin(context.Background(), "hermes", testUserPassword)
		if err == nil || !strings.Contains(err.Error(), "invalid_request: Invalid code") {
			t.Fatalf("PasswordLogin() error = %v, want OAuth error description", err)
		}
		if strings.Contains(err.Error(), "secret-code") || strings.Contains(err.Error(), testUserPassword) {
			t.Errorf("error leaked code or password: %v", err)
		}
	})
}

func TestLongLivedTokenAndRefreshTokenWSMethods(t *testing.T) {
	ats, c := newAuthTestServer(t, nil)
	ats.mu.Lock()
	ats.wsToken = "user-access-token"
	ats.wsVerify = func(token string, cmd map[string]any) wsReply {
		switch cmd["type"] {
		case "auth/long_lived_access_token":
			if cmd["lifespan"] != float64(365) || cmd["client_name"] != "Crossplane" {
				t.Errorf("long-lived token params = %v", cmd)
			}
			return wsReply{Result: "LLT-SECRET-TOKEN"}
		case "auth/refresh_tokens":
			return wsReply{Result: []map[string]any{
				{"id": "rt-1", "client_id": "http://ha/", "client_name": "Crossplane", "type": "long_lived_access_token", "created_at": "2026-12-25T18:00:00+00:00", "auth_provider_type": nil},
				{"id": "rt-2", "client_id": nil, "client_name": nil, "type": "normal", "created_at": 101, "auth_provider_type": "homeassistant"},
			}}
		case "auth/delete_refresh_token":
			if cmd["refresh_token_id"] == "gone" {
				return wsReply{ErrCode: "invalid_token_id", ErrMsg: "Received invalid token"}
			}
			if cmd["refresh_token_id"] == "boom" {
				return wsReply{ErrCode: "other", ErrMsg: "failed"}
			}
			return wsReply{Result: map[string]any{}}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	}
	ats.mu.Unlock()
	ctx := context.Background()

	tok, err := c.CreateLongLivedAccessToken(ctx, "user-access-token", 365, "Crossplane")
	if err != nil || tok != "LLT-SECRET-TOKEN" {
		t.Fatalf("CreateLongLivedAccessToken() = %q, %v", tok, err)
	}
	tokens, err := c.ListRefreshTokens(ctx, "user-access-token")
	if err != nil || len(tokens) != 2 || tokens[0].ID != "rt-1" || tokens[0].ClientName != "Crossplane" || tokens[0].Type != TokenTypeLongLivedAccessToken {
		t.Fatalf("ListRefreshTokens() = %+v, %v", tokens, err)
	}
	if tokens[0].CreatedAt.Year() != 2026 || tokens[1].CreatedAt.Unix() != 101 {
		t.Errorf("created_at parsing = %v / %v", tokens[0].CreatedAt, tokens[1].CreatedAt)
	}
	if err := c.DeleteRefreshToken(ctx, "user-access-token", "rt-1"); err != nil {
		t.Errorf("DeleteRefreshToken() error: %v", err)
	}
	if err := c.DeleteRefreshToken(ctx, "user-access-token", "gone"); err != nil {
		t.Errorf("DeleteRefreshToken(missing) error = %v, want nil", err)
	}
	if err := c.DeleteRefreshToken(ctx, "user-access-token", "boom"); err == nil {
		t.Errorf("DeleteRefreshToken(boom) error = nil, want error")
	}

	// Authentication with a wrong user access token fails without leaking it.
	_, err = c.CreateLongLivedAccessToken(ctx, "wrong-user-token", 365, "Crossplane")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("CreateLongLivedAccessToken(wrong token) error = %v, want ErrUnauthorized", err)
	}
	if strings.Contains(err.Error(), "wrong-user-token") || strings.Contains(err.Error(), "LLT-SECRET-TOKEN") {
		t.Errorf("error leaked token: %v", err)
	}
	if _, err := c.CreateLongLivedAccessToken(ctx, "user-access-token", 0, "Crossplane"); err == nil {
		t.Errorf("CreateLongLivedAccessToken(lifespan 0) error = nil, want error")
	}
}
