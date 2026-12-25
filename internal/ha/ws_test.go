package ha

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const testToken = "super-secret-long-lived-token"

type wsServerFunc func(ctx context.Context, conn *websocket.Conn)

func newWSServer(t *testing.T, fn wsServerFunc) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websocket" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("websocket.Accept: %v", err)
			return
		}
		defer conn.CloseNow()
		fn(r.Context(), conn)
	}))
}

func newTestClient(t *testing.T, srv *httptest.Server, timeout time.Duration) *Client {
	t.Helper()
	cfg, err := ParseCredentials([]byte(`{"url":"` + srv.URL + `","token":"` + testToken + `","timeout":"` + timeout.String() + `"}`))
	if err != nil {
		t.Fatalf("ParseCredentials: %v", err)
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

func readJSON(t *testing.T, ctx context.Context, conn *websocket.Conn) map[string]any {
	t.Helper()
	typ, data, err := conn.Read(ctx)
	if err != nil {
		t.Errorf("server read: %v", err)
		return nil
	}
	if typ != websocket.MessageText {
		t.Errorf("server read type = %v, want text", typ)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Errorf("server unmarshal: %v", err)
	}
	return m
}

func writeJSON(t *testing.T, ctx context.Context, conn *websocket.Conn, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Errorf("marshal: %v", err)
		return
	}
	if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
		t.Errorf("server write: %v", err)
	}
}

func TestWSCommandSuccess(t *testing.T) {
	srv := newWSServer(t, func(ctx context.Context, conn *websocket.Conn) {
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_required", "ha_version": "2026.12.0"})
		auth := readJSON(t, ctx, conn)
		if auth["type"] != "auth" || auth["access_token"] != testToken {
			t.Errorf("auth message = %v", auth)
		}
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_ok", "ha_version": "2026.12.0"})
		cmd := readJSON(t, ctx, conn)
		if cmd["type"] != "test/command" || cmd["id"] != float64(1) || cmd["name"] != "kitchen" {
			t.Errorf("command = %v", cmd)
		}
		// An event for the same id must be ignored while waiting for the result.
		writeJSON(t, ctx, conn, map[string]any{"id": 1, "type": "event", "event": map[string]any{"x": 1}})
		// An unrelated message must be ignored too.
		writeJSON(t, ctx, conn, map[string]any{"id": 2, "type": "result", "success": false})
		writeJSON(t, ctx, conn, map[string]any{"id": 1, "type": "result", "success": true, "result": map[string]any{"value": "ok", "count": 3}})
	})
	defer srv.Close()

	c := newTestClient(t, srv, 3*time.Second)
	var out struct {
		Value string `json:"value"`
		Count int    `json:"count"`
	}
	if err := c.WSCommand(context.Background(), "test/command", map[string]any{"name": "kitchen"}, &out); err != nil {
		t.Fatalf("WSCommand() error: %v", err)
	}
	if out.Value != "ok" || out.Count != 3 {
		t.Errorf("result = %+v, want value=ok count=3", out)
	}
}

func TestWSAuthInvalid(t *testing.T) {
	srv := newWSServer(t, func(ctx context.Context, conn *websocket.Conn) {
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_required"})
		_ = readJSON(t, ctx, conn)
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_invalid", "message": "Invalid access token"})
	})
	defer srv.Close()

	c := newTestClient(t, srv, 2*time.Second)
	err := c.WSCommand(context.Background(), "test/command", nil, nil)
	if err == nil {
		t.Fatal("WSCommand() error = nil, want auth error")
	}
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("error = %v, want errors.Is ErrUnauthorized", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error leaked token: %v", err)
	}
}

func TestWSCommandErrorResult(t *testing.T) {
	srv := newWSServer(t, func(ctx context.Context, conn *websocket.Conn) {
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_required"})
		_ = readJSON(t, ctx, conn)
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_ok"})
		_ = readJSON(t, ctx, conn)
		writeJSON(t, ctx, conn, map[string]any{
			"id": 1, "type": "result", "success": false,
			"error": map[string]any{"code": "not_found", "message": "Unable to find pipeline_id xyz"},
		})
	})
	defer srv.Close()

	c := newTestClient(t, srv, 2*time.Second)
	err := c.WSCommand(context.Background(), "test/command", nil, nil)
	if err == nil {
		t.Fatal("WSCommand() error = nil, want WSError")
	}
	var wsErr *WSError
	if !errors.As(err, &wsErr) {
		t.Fatalf("error = %T %v, want *WSError", err, err)
	}
	if wsErr.Code != "not_found" || !strings.Contains(wsErr.Message, "pipeline_id") {
		t.Errorf("WSError = %+v", wsErr)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("errors.Is(err, ErrNotFound) = false")
	}
}

func TestWSCommandTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := newWSServer(t, func(ctx context.Context, conn *websocket.Conn) {
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_required"})
		_ = readJSON(t, ctx, conn)
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_ok"})
		_ = readJSON(t, ctx, conn)
		<-release
	})
	defer func() {
		close(release)
		srv.Close()
	}()

	c := newTestClient(t, srv, 200*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := c.WSCommand(ctx, "test/command", nil, nil)
	if err == nil {
		t.Fatal("WSCommand() error = nil, want timeout")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error leaked token: %v", err)
	}
}
