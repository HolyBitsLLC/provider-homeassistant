package ha

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRunSubentryFlow(t *testing.T) {
	const secretToken = "subentry-secret-token"
	var (
		mu         sync.Mutex
		startBody  map[string]any
		stepBody   map[string]any
		stepCalled bool
		aborted    bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/subentries/flow":
			if err := json.NewDecoder(r.Body).Decode(&startBody); err != nil {
				t.Errorf("decode start: %v", err)
			}
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "sf-1", "step_id": "user",
				"data_schema": []map[string]any{{"name": "host"}, {"name": "token"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/subentries/flow/sf-1":
			if err := json.NewDecoder(r.Body).Decode(&stepBody); err != nil {
				t.Errorf("decode step: %v", err)
			}
			stepCalled = true
			if stepBody["host"] == "bad" {
				writeREST(t, w, 200, map[string]any{
					"type": "form", "flow_id": "sf-1", "step_id": "user",
					"data_schema": []map[string]any{{"name": "token"}},
					"errors":      map[string]string{"token": "invalid_token"},
				})
				return
			}
			writeREST(t, w, 200, map[string]any{
				"type": "create_entry", "flow_id": "sf-1", "title": "Attic",
				"unique_id": "attic-1", "handler": []string{"entry-1", "sensor"},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/config/config_entries/subentries/flow/"):
			aborted = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	cfg, err := ParseCredentials([]byte(`{"url":"` + srv.URL + `","token":"` + testToken + `","timeout":"3s"}`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	out, err := c.RunSubentryFlow(ctx, "entry-1", "sensor", map[string]map[string]any{
		"user": {"host": "10.0.0.9", "token": secretToken},
	})
	if err != nil {
		t.Fatalf("RunSubentryFlow() error: %v", err)
	}
	if out.Title != "Attic" || out.UniqueID == nil || *out.UniqueID != "attic-1" {
		t.Errorf("outcome = %+v", out)
	}
	mu.Lock()
	handler, ok := startBody["handler"].([]any)
	if !ok || len(handler) != 2 || handler[0] != "entry-1" || handler[1] != "sensor" {
		t.Errorf("start handler = %v, want [entry-1 sensor]", startBody["handler"])
	}
	if !stepCalled || stepBody["host"] != "10.0.0.9" || stepBody["token"] != secretToken {
		t.Errorf("step body = %v", stepBody)
	}
	if aborted {
		t.Errorf("successful flow was aborted")
	}
	mu.Unlock()

	// Rejected form produces a sanitized FlowFormError and aborts the flow.
	_, err = c.RunSubentryFlow(ctx, "entry-1", "sensor", map[string]map[string]any{
		"user": {"host": "bad", "token": secretToken},
	})
	if err == nil {
		t.Fatal("RunSubentryFlow(bad) error = nil")
	}
	var formErr *FlowFormError
	if !errAs(err, &formErr) || !strings.Contains(err.Error(), "token: invalid_token") {
		t.Fatalf("error = %T %v, want FlowFormError with field code", err, err)
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Errorf("error leaked sensitive field: %v", err)
	}
	mu.Lock()
	if !aborted {
		t.Errorf("failed flow was not aborted")
	}
	mu.Unlock()

	// Missing step produces a FlowStepMissingError.
	_, err = c.RunSubentryFlow(ctx, "entry-1", "sensor", nil)
	if err == nil || !strings.Contains(err.Error(), "asked for step") {
		t.Fatalf("RunSubentryFlow(no steps) error = %v, want missing step", err)
	}
}

func errAs(err error, target **FlowFormError) bool {
	fe, ok := err.(*FlowFormError)
	if ok {
		*target = fe
	}
	return ok
}

func TestConfigSubentryWSMethods(t *testing.T) {
	var mu sync.Mutex
	var cmds []map[string]any
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "config_entries/subentries/list":
			return wsReply{Result: []map[string]any{{
				"subentry_id": "sub-1", "subentry_type": "sensor", "title": "Attic", "unique_id": "attic-1",
			}}}
		case "config_entries/subentries/update":
			return wsReply{Result: nil}
		case "config_entries/subentries/delete":
			if cmd["subentry_id"] == "gone" {
				return wsReply{ErrCode: "not_found", ErrMsg: "Config subentry not found"}
			}
			return wsReply{Result: nil}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	subs, err := c.ListConfigSubentries(ctx, "entry-1")
	if err != nil || len(subs) != 1 || subs[0].SubentryID != "sub-1" || subs[0].SubentryType != "sensor" || subs[0].UniqueID == nil || *subs[0].UniqueID != "attic-1" {
		t.Fatalf("ListConfigSubentries() = %+v, %v", subs, err)
	}
	if err := c.UpdateConfigSubentryTitle(ctx, "entry-1", "sub-1", "New Title"); err != nil {
		t.Fatalf("UpdateConfigSubentryTitle() error: %v", err)
	}
	upd := cmds[len(cmds)-1]
	if upd["entry_id"] != "entry-1" || upd["subentry_id"] != "sub-1" || upd["title"] != "New Title" {
		t.Errorf("update params = %v", upd)
	}
	if err := c.DeleteConfigSubentry(ctx, "entry-1", "sub-1"); err != nil {
		t.Errorf("DeleteConfigSubentry() error: %v", err)
	}
	if err := c.DeleteConfigSubentry(ctx, "entry-1", "gone"); err != nil {
		t.Errorf("DeleteConfigSubentry(missing) error = %v, want nil", err)
	}
}
