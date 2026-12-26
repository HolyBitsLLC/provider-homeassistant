package longlivedtoken

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

// TestLongLivedTokenWithHTTPTestServer exercises the real Home Assistant
// client against httptest REST + WebSocket mocks for the full password login,
// token mint, refresh-token listing, connection Secret publish, stable
// observation, and deletion revocation flow.
func TestLongLivedTokenWithHTTPTestServer(t *testing.T) {
	const (
		username    = "hermes"
		password    = "hermes-http-password"
		mintedToken = "http-minted-secret-token"
		clientName  = "Crossplane"
	)
	var (
		mu               sync.Mutex
		loginStarts      int
		stepSubmissions  int
		tokenExchanges   int
		revokes          []string
		mintCalls        int
		refreshListCalls int
		deletedTokens    []string
		tokens           []ha.RefreshToken
	)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/websocket" {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Errorf("websocket.Accept: %v", err)
				return
			}
			defer conn.CloseNow()
			ctx := r.Context()
			writeWS := func(v any) {
				b, _ := json.Marshal(v)
				_ = conn.Write(ctx, websocket.MessageText, b)
			}
			readWS := func() map[string]any {
				_, data, err := conn.Read(ctx)
				if err != nil {
					t.Errorf("ws read: %v", err)
					return nil
				}
				var m map[string]any
				_ = json.Unmarshal(data, &m)
				return m
			}
			writeWS(map[string]any{"type": "auth_required", "ha_version": "2026.12.3"})
			auth := readWS()
			if auth["type"] != "auth" || auth["access_token"] != "user-access-token" {
				writeWS(map[string]any{"type": "auth_invalid", "message": "Invalid access token"})
				return
			}
			writeWS(map[string]any{"type": "auth_ok"})
			cmd := readWS()
			mu.Lock()
			var result any
			var errCode, errMsg string
			switch cmd["type"] {
			case "auth/long_lived_access_token":
				mintCalls++
				if cmd["lifespan"] != float64(365) || cmd["client_name"] != clientName {
					t.Errorf("mint params = %v", cmd)
				}
				tokens = append(tokens, ha.RefreshToken{
					ID: "rt-http-1", ClientName: clientName,
					Type: ha.TokenTypeLongLivedAccessToken, CreatedAt: time.Unix(1000, 0),
				})
				result = mintedToken
			case "auth/refresh_tokens":
				refreshListCalls++
				list := make([]map[string]any, 0, len(tokens))
				for _, t := range tokens {
					list = append(list, map[string]any{
						"id": t.ID, "client_name": t.ClientName, "type": t.Type,
						"client_id": "http://ha/", "created_at": t.CreatedAt.Format(time.RFC3339Nano),
						"auth_provider_type": nil,
					})
				}
				result = list
			case "auth/delete_refresh_token":
				id, _ := cmd["refresh_token_id"].(string)
				deletedTokens = append(deletedTokens, id)
				for i := range tokens {
					if tokens[i].ID == id {
						tokens = append(tokens[:i], tokens[i+1:]...)
						break
					}
				}
				result = map[string]any{}
			default:
				errCode, errMsg = "unknown_command", "unknown"
			}
			mu.Unlock()
			if errCode != "" {
				writeWS(map[string]any{"id": cmd["id"], "type": "result", "success": false, "error": map[string]any{"code": errCode, "message": errMsg}})
				return
			}
			writeWS(map[string]any{"id": cmd["id"], "type": "result", "success": true, "result": result})
			return
		}

		if r.Header.Get("Authorization") != "" {
			t.Errorf("auth request unexpectedly sent Authorization header")
		}
		writeJSON := func(status int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		clientID := srv.URL + "/"
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow":
			mu.Lock()
			loginStarts++
			mu.Unlock()
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["client_id"] != clientID || body["redirect_uri"] != clientID {
				t.Errorf("login start body = %v", body)
			}
			writeJSON(200, map[string]any{
				"type": "form", "flow_id": "lf-http", "step_id": "init",
				"data_schema": []map[string]any{{"name": "username"}, {"name": "password"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/auth/login_flow/lf-http":
			mu.Lock()
			stepSubmissions++
			mu.Unlock()
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["client_id"] != clientID || body["username"] != username || body["password"] != password {
				t.Errorf("login step body keys = %v", body)
			}
			writeJSON(200, map[string]any{"type": "create_entry", "flow_id": "lf-http", "result": "http-auth-code"})
		case r.Method == http.MethodPost && r.URL.Path == "/auth/token":
			mu.Lock()
			tokenExchanges++
			mu.Unlock()
			_ = r.ParseForm()
			if r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != "http-auth-code" || r.PostForm.Get("client_id") != clientID {
				t.Errorf("token form = %v", r.PostForm)
			}
			writeJSON(200, map[string]any{
				"access_token": "user-access-token", "refresh_token": "temp-session-token",
				"expires_in": 1800, "token_type": "Bearer",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/auth/revoke":
			mu.Lock()
			_ = r.ParseForm()
			revokes = append(revokes, r.PostForm.Get("token"))
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected REST request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	cfg, err := ha.ParseCredentials([]byte(fmt.Sprintf(`{"url":%q,"token":"provider-admin-token","timeout":"3s"}`, srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	realClient, err := ha.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	scheme := testScheme(t)
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-password", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"password": []byte(password)},
	}).Build()
	ext := &external{client: realClient, kube: kube, namespace: "crossplane-system"}
	cr := withConnectionSecret(newCR(), "hermes-token")
	cr.Spec.ForProvider.Username = username
	cr.Spec.ForProvider.PasswordSecretRef = v1alpha1.SecretKeySelector{Name: "hermes-password", Key: "password"}
	ctx := context.Background()

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v", obs, err)
	}
	creation, err := ext.Create(ctx, cr)
	if err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if string(creation.ConnectionDetails["token"]) != mintedToken {
		t.Fatalf("created token mismatch")
	}
	publish(t, kube, scheme, cr, creation.ConnectionDetails)
	if got := string(getSecret(t, kube, "hermes-token").Data["token"]); got != mintedToken {
		t.Errorf("connection Secret token = %q", got)
	}
	if cr.Status.AtProvider.RefreshTokenID != "rt-http-1" {
		t.Errorf("status refreshTokenId = %q, want rt-http-1", cr.Status.AtProvider.RefreshTokenID)
	}
	statusJSON, _ := json.Marshal(cr.Status)
	if strings.Contains(string(statusJSON), mintedToken) || strings.Contains(string(statusJSON), password) || strings.Contains(string(statusJSON), "temp-session-token") {
		t.Errorf("status leaked secret material: %s", statusJSON)
	}

	mu.Lock()
	if loginStarts != 1 || stepSubmissions != 1 || tokenExchanges != 1 || mintCalls != 1 {
		t.Errorf("create request counts: login=%d step=%d token=%d mint=%d", loginStarts, stepSubmissions, tokenExchanges, mintCalls)
	}
	if refreshListCalls != 2 {
		t.Errorf("refresh-token list calls = %d, want 2 (before/after mint)", refreshListCalls)
	}
	if len(revokes) != 1 || revokes[0] != "temp-session-token" {
		t.Errorf("temporary session revocations = %v", revokes)
	}
	mu.Unlock()

	// Observe is stable and makes no Home Assistant requests.
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v", obs, err)
	}
	mu.Lock()
	if loginStarts != 1 || mintCalls != 1 || refreshListCalls != 2 {
		t.Errorf("stable observe made Home Assistant requests")
	}
	mu.Unlock()

	// Delete logs in as the target user and revokes the matching token.
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if loginStarts != 2 || tokenExchanges != 2 || refreshListCalls != 3 || mintCalls != 1 {
		t.Errorf("delete request counts: login=%d token=%d refresh=%d mint=%d", loginStarts, tokenExchanges, refreshListCalls, mintCalls)
	}
	if len(deletedTokens) != 1 || deletedTokens[0] != "rt-http-1" {
		t.Errorf("deleted refresh tokens = %v, want [rt-http-1]", deletedTokens)
	}
	if len(revokes) != 2 || revokes[1] != "temp-session-token" {
		t.Errorf("session revocations after delete = %v", revokes)
	}
}
