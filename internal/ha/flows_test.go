package ha

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func newRESTClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Unauthorized"}`))
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	cfg, err := ParseCredentials([]byte(`{"url":"` + srv.URL + `","token":"` + testToken + `","timeout":"3s"}`))
	if err != nil {
		t.Fatalf("ParseCredentials: %v", err)
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

func writeREST(t *testing.T, w http.ResponseWriter, status int, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Errorf("encode response: %v", err)
	}
}

func TestRunConfigFlowFormMenuProgressCreateEntry(t *testing.T) {
	const secretPassword = "s3cret-password-value"
	var (
		mu                sync.Mutex
		sawFormSubmission bool
		sawMenuSubmission bool
		sawGet            bool
		aborted           bool
	)

	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode init: %v", err)
			}
			if body["handler"] != "shelly" {
				t.Errorf("handler = %v, want shelly", body["handler"])
			}
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "flow-1", "step_id": "user",
				"data_schema": []map[string]any{{"name": "host"}, {"name": "password"}},
				"errors":      map[string]string{},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow/flow-1":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode step: %v", err)
			}
			if body["host"] == "10.0.0.5" {
				if body["password"] != secretPassword {
					t.Errorf("password not forwarded to HA")
				}
				sawFormSubmission = true
				// Menu options may be an object mapping step_id to label.
				writeREST(t, w, 200, map[string]any{
					"type": "menu", "flow_id": "flow-1", "step_id": "pick",
					"menu_options": map[string]string{"wifi": "Wi-Fi", "cloud": "Cloud"},
				})
				return
			}
			if body["next_step_id"] == "wifi" {
				sawMenuSubmission = true
				writeREST(t, w, 200, map[string]any{"type": "progress", "flow_id": "flow-1", "step_id": "discovery"})
				return
			}
			t.Errorf("unexpected flow submission: %v", body)
			writeREST(t, w, 400, map[string]string{"message": "unexpected"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/config/config_entries/flow/flow-1":
			sawGet = true
			writeREST(t, w, 200, map[string]any{
				"type": "create_entry", "flow_id": "flow-1", "title": "Shelly",
				"result": map[string]any{"entry_id": "entry-123", "domain": "shelly", "title": "Shelly"},
			})
		case r.Method == http.MethodDelete:
			aborted = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	entryID, err := c.RunConfigFlow(context.Background(), "shelly", map[string]map[string]any{
		"user": {"host": "10.0.0.5", "password": secretPassword},
		"pick": {"next_step_id": "wifi"},
	})
	if err != nil {
		t.Fatalf("RunConfigFlow() error: %v", err)
	}
	if entryID != "entry-123" {
		t.Errorf("entryID = %q, want entry-123", entryID)
	}
	if !sawFormSubmission || !sawMenuSubmission || !sawGet {
		t.Errorf("flow was not walked fully: form=%v menu=%v get=%v", sawFormSubmission, sawMenuSubmission, sawGet)
	}
	if aborted {
		t.Errorf("flow was aborted on success")
	}
}

func TestRunConfigFlowFormErrorAbortsWithoutLeaking(t *testing.T) {
	const secretPassword = "hunter2-secret-value"
	var (
		mu        sync.Mutex
		submitted string
		aborted   bool
	)
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow":
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "flow-1", "step_id": "user",
				"data_schema": []map[string]any{{"name": "password"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow/flow-1":
			b, _ := json.Marshal(mustDecodeBody(t, r))
			submitted = string(b)
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "flow-1", "step_id": "user",
				"data_schema": []map[string]any{{"name": "password"}},
				"errors":      map[string]string{"password": "invalid_auth"},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/config/config_entries/flow/flow-1":
			aborted = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	_, err := c.RunConfigFlow(context.Background(), "shelly", map[string]map[string]any{
		"user": {"password": secretPassword},
	})
	if err == nil {
		t.Fatal("RunConfigFlow() error = nil, want form error")
	}
	var formErr *FlowFormError
	if !errors.As(err, &formErr) {
		t.Fatalf("error = %T %v, want *FlowFormError", err, err)
	}
	if !strings.Contains(err.Error(), "password: invalid_auth") {
		t.Errorf("error = %q, want field error code", err.Error())
	}
	if strings.Contains(err.Error(), secretPassword) {
		t.Errorf("error leaked submitted secret: %v", err)
	}
	if !strings.Contains(submitted, secretPassword) {
		t.Errorf("mock server never received the secret; test is not exercising submission")
	}
	if !aborted {
		t.Errorf("flow was not aborted after form error")
	}
}

func TestRunConfigFlowMissingStepAborts(t *testing.T) {
	var aborted bool
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow":
			writeREST(t, w, 200, map[string]any{
				"type": "menu", "flow_id": "flow-2", "step_id": "pick",
				"menu_options": []string{"wifi", "cloud"},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/config/config_entries/flow/flow-2":
			aborted = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	_, err := c.RunConfigFlow(context.Background(), "shelly", nil)
	if err == nil {
		t.Fatal("RunConfigFlow() error = nil, want missing step")
	}
	var missing *FlowStepMissingError
	if !errors.As(err, &missing) {
		t.Fatalf("error = %T %v, want *FlowStepMissingError", err, err)
	}
	if !strings.Contains(err.Error(), `"pick"`) || !strings.Contains(err.Error(), `"wifi"`) {
		t.Errorf("error = %q, want step and menu options", err.Error())
	}
	if !aborted {
		t.Errorf("flow was not aborted after missing step")
	}
}

func TestRunConfigFlowMenuRejectsInvalidChoiceWithoutLeaking(t *testing.T) {
	const secretChoice = "secret-choice-value"
	var aborted bool
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow":
			writeREST(t, w, 200, map[string]any{
				"type": "menu", "flow_id": "flow-3", "step_id": "pick",
				"menu_options": []string{"wifi"},
			})
		case r.Method == http.MethodDelete:
			aborted = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	_, err := c.RunConfigFlow(context.Background(), "shelly", map[string]map[string]any{
		"pick": {"next_step_id": secretChoice},
	})
	if err == nil {
		t.Fatal("RunConfigFlow() error = nil, want invalid menu choice")
	}
	if strings.Contains(err.Error(), secretChoice) {
		t.Errorf("error leaked menu choice: %v", err)
	}
	if !aborted {
		t.Errorf("flow was not aborted after invalid menu answer")
	}
}

func TestRunConfigFlowAbort(t *testing.T) {
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeREST(t, w, 200, map[string]any{"type": "abort", "flow_id": "flow-4", "reason": "already_configured"})
	}))
	_, err := c.RunConfigFlow(context.Background(), "shelly", nil)
	if err == nil {
		t.Fatal("RunConfigFlow() error = nil, want abort")
	}
	var aborted *FlowAbortedError
	if !errors.As(err, &aborted) || aborted.Reason != "already_configured" {
		t.Fatalf("error = %v, want FlowAbortedError already_configured", err)
	}
}

func TestRunConfigFlowEmptyStepObject(t *testing.T) {
	var sawEmpty bool
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow":
			writeREST(t, w, 200, map[string]any{"type": "form", "flow_id": "f-empty", "step_id": "confirm"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/flow/f-empty":
			body := mustDecodeBody(t, r)
			if len(body) == 0 {
				sawEmpty = true
			}
			writeREST(t, w, 200, map[string]any{"type": "create_entry", "flow_id": "f-empty", "result": map[string]any{"entry_id": "e-empty"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	// A step present with empty fields JSON must be submitted as {}.
	entryID, err := c.RunConfigFlow(context.Background(), "demo", map[string]map[string]any{"confirm": {}})
	if err != nil || entryID != "e-empty" {
		t.Fatalf("RunConfigFlow() = %q, %v", entryID, err)
	}
	if !sawEmpty {
		t.Errorf("empty form was not submitted as an empty object")
	}
}

func mustDecodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
		t.Errorf("decode request body: %v", err)
	}
	return out
}

func TestReadOptionsFormAbortsAndReturnsCurrentValues(t *testing.T) {
	var aborted bool
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/config/config_entries/options/flow":
			body := mustDecodeBody(t, r)
			if body["handler"] != "entry-1" {
				t.Errorf("options init handler = %v, want entry-1", body["handler"])
			}
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "of-1", "step_id": "init",
				"data_schema": []map[string]any{
					{"name": "host", "type": "string", "description": map[string]any{"suggested_value": "old-host"}},
					{"name": "port", "type": "integer", "default": 8123},
					{"name": "unset", "type": "string", "default": nil},
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/config/config_entries/options/flow/of-1":
			aborted = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	form, err := c.ReadOptionsForm(context.Background(), "entry-1")
	if err != nil {
		t.Fatalf("ReadOptionsForm() error: %v", err)
	}
	if !aborted {
		t.Errorf("options flow was not aborted after reading")
	}
	if form.StepID != "init" {
		t.Errorf("StepID = %q, want init", form.StepID)
	}
	if form.Current["host"] != "old-host" {
		t.Errorf("Current[host] = %v, want old-host", form.Current["host"])
	}
	if form.Current["port"] != float64(8123) {
		t.Errorf("Current[port] = %v, want 8123", form.Current["port"])
	}
	if _, ok := form.Current["unset"]; ok {
		t.Errorf("Current[unset] should be absent")
	}
}

func TestReadOptionsFormMenuUnsupported(t *testing.T) {
	var aborted bool
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			writeREST(t, w, 200, map[string]any{"type": "menu", "flow_id": "of-menu", "step_id": "init", "menu_options": []string{"a", "b"}})
		case http.MethodDelete:
			aborted = true
			writeREST(t, w, 200, map[string]string{"message": "Flow aborted"})
		}
	}))
	_, err := c.ReadOptionsForm(context.Background(), "entry-1")
	if !errors.Is(err, ErrOptionsMenuUnsupported) {
		t.Fatalf("error = %v, want ErrOptionsMenuUnsupported", err)
	}
	if !aborted {
		t.Errorf("menu options flow was not aborted")
	}
}

func TestRunOptionsFlowOverlaysCurrentValues(t *testing.T) {
	var (
		mu    sync.Mutex
		posts []map[string]any
	)
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body := mustDecodeBody(t, r)
		switch {
		case r.URL.Path == "/api/config/config_entries/options/flow":
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "of-2", "step_id": "init",
				"data_schema": []map[string]any{
					{"name": "host", "type": "string", "description": map[string]any{"suggested_value": "old"}},
					{"name": "token", "type": "string", "description": map[string]any{"suggested_value": "keep-me"}},
					{"name": "flag", "type": "boolean", "default": true},
					{"name": "section", "type": "expandable", "schema": []map[string]any{
						{"name": "a", "type": "integer", "description": map[string]any{"suggested_value": 1}},
						{"name": "b", "type": "integer", "description": map[string]any{"suggested_value": 2}},
					}},
				},
			})
		case r.URL.Path == "/api/config/config_entries/options/flow/of-2" && len(posts) == 0:
			posts = append(posts, body)
			writeREST(t, w, 200, map[string]any{
				"type": "form", "flow_id": "of-2", "step_id": "advanced",
				"data_schema": []map[string]any{
					{"name": "foo", "type": "string", "description": map[string]any{"suggested_value": "oldfoo"}},
					{"name": "bar", "type": "string", "default": "keepbar"},
				},
			})
		case r.URL.Path == "/api/config/config_entries/options/flow/of-2" && len(posts) == 1:
			posts = append(posts, body)
			writeREST(t, w, 200, map[string]any{"type": "create_entry", "flow_id": "of-2", "result": true})
		default:
			t.Errorf("unexpected POST %s (posts=%d)", r.URL.Path, len(posts))
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	err := c.RunOptionsFlow(context.Background(), "entry-1", map[string]map[string]any{
		"init":     {"host": "new", "token": nil, "section": map[string]any{"a": float64(10)}},
		"advanced": {"foo": "newfoo"},
	})
	if err != nil {
		t.Fatalf("RunOptionsFlow() error: %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("submitted forms = %d, want 2", len(posts))
	}
	first := posts[0]
	if first["host"] != "new" {
		t.Errorf("first form host = %v, want new", first["host"])
	}
	if first["flag"] != true {
		t.Errorf("first form flag = %v, want preserved true", first["flag"])
	}
	if _, ok := first["token"]; ok {
		t.Errorf("first form token should have been removed by nil")
	}
	section, ok := first["section"].(map[string]any)
	if !ok || section["a"] != float64(10) || section["b"] != float64(2) {
		t.Errorf("first form section = %v, want a=10 b=2", first["section"])
	}
	second := posts[1]
	if second["foo"] != "newfoo" || second["bar"] != "keepbar" {
		t.Errorf("second form = %v, want foo=newfoo bar=keepbar", second)
	}
}

func TestRunOptionsFlowNotShownStep(t *testing.T) {
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config/config_entries/options/flow" {
			writeREST(t, w, 200, map[string]any{"type": "form", "flow_id": "of-3", "step_id": "init", "data_schema": []map[string]any{}})
			return
		}
		writeREST(t, w, 200, map[string]any{"type": "create_entry", "flow_id": "of-3", "result": true})
	}))
	err := c.RunOptionsFlow(context.Background(), "entry-1", map[string]map[string]any{"nope": {"x": true}})
	if err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("RunOptionsFlow() error = %v, want not-shown step error", err)
	}
}

func TestRESTSecurityAndErrors(t *testing.T) {
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/entry/missing"):
			writeREST(t, w, 404, map[string]string{"message": "Invalid entry specified"})
		case r.URL.Path == "/api/config/config_entries/entry":
			writeREST(t, w, 500, map[string]string{"message": "boom"})
		}
	}))

	if err := c.DeleteConfigEntry(context.Background(), "missing"); err != nil {
		t.Errorf("DeleteConfigEntry(404) error = %v, want nil", err)
	}

	_, err := c.ListConfigEntries(context.Background(), "shelly")
	if err == nil {
		t.Fatal("ListConfigEntries() error = nil, want 500")
	}
	if !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("error = %v, want HTTP 500 and boom", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error leaked token: %v", err)
	}
}

func TestRESTUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeREST(t, w, 401, map[string]string{"message": "Unauthorized"})
	}))
	defer srv.Close()
	cfg, _ := ParseCredentials([]byte(`{"url":"` + srv.URL + `","token":"bad-token-value","timeout":"2s"}`))
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.ListConfigEntries(context.Background(), "")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("error = %v, want ErrUnauthorized", err)
	}
	if strings.Contains(err.Error(), "bad-token-value") {
		t.Errorf("error leaked token: %v", err)
	}
}
