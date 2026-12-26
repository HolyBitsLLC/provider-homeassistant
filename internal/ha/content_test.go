package ha

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func commandsOfType(cmds []map[string]any, typ string) []map[string]any {
	var out []map[string]any
	for _, cmd := range cmds {
		if cmd["type"] == typ {
			out = append(out, cmd)
		}
	}
	return out
}

func TestConfigItemRESTMethods(t *testing.T) {
	var (
		mu     sync.Mutex
		items  = map[string]json.RawMessage{}
		posts  []string
		reads  int
		dels   int
		failAt string
	)
	const secretConfig = "top-secret-config-value"
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if failAt != "" && r.Method == failAt {
			writeREST(t, w, 500, map[string]string{"message": "boom"})
			return
		}
		const prefix = "/api/config/automation/config/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, prefix)
		switch r.Method {
		case http.MethodGet:
			reads++
			raw, ok := items[key]
			if !ok {
				writeREST(t, w, 404, map[string]string{"message": "Resource not found"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(raw)
		case http.MethodPost:
			posts = append(posts, key)
			var body json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			items[key] = body
			writeREST(t, w, 200, map[string]string{"result": "ok"})
		case http.MethodDelete:
			dels++
			if _, ok := items[key]; !ok {
				// Verified HA 2026.12 config/view.py returns HTTP 400.
				writeREST(t, w, 400, map[string]string{"message": "Resource not found"})
				return
			}
			delete(items, key)
			writeREST(t, w, 200, map[string]string{"result": "ok"})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	ctx := context.Background()

	if _, found, err := c.GetConfigItem(ctx, ConfigComponentAutomation, "a1"); err != nil || found {
		t.Fatalf("GetConfigItem(missing) = found %v, err %v; want false, nil", found, err)
	}
	cfg := json.RawMessage(`{"id":"a1","alias":"` + secretConfig + `","triggers":[],"actions":[]}`)
	if err := c.SaveConfigItem(ctx, ConfigComponentAutomation, "a1", cfg); err != nil {
		t.Fatalf("SaveConfigItem() error: %v", err)
	}
	if len(posts) != 1 || posts[0] != "a1" {
		t.Fatalf("posts = %v", posts)
	}
	got, found, err := c.GetConfigItem(ctx, ConfigComponentAutomation, "a1")
	if err != nil || !found {
		t.Fatalf("GetConfigItem() found=%v err=%v", found, err)
	}
	var gotObj, wantObj map[string]any
	if err := json.Unmarshal(got, &gotObj); err != nil {
		t.Fatalf("decode got: %v", err)
	}
	if err := json.Unmarshal(cfg, &wantObj); err != nil {
		t.Fatalf("decode want: %v", err)
	}
	if !ValuesEqual(gotObj, wantObj) {
		t.Errorf("stored config = %s, want %s", got, cfg)
	}

	// Deleting a missing config (HA returns 400) is a no-op and confirmed by GET.
	if err := c.DeleteConfigItem(ctx, ConfigComponentAutomation, "missing"); err != nil {
		t.Fatalf("DeleteConfigItem(missing) error: %v", err)
	}
	if err := c.DeleteConfigItem(ctx, ConfigComponentAutomation, "a1"); err != nil {
		t.Fatalf("DeleteConfigItem() error: %v", err)
	}
	if len(items) != 0 || dels != 2 {
		t.Errorf("items = %v, dels = %d", items, dels)
	}

	// An error while the item still exists is surfaced without echoing config.
	items["a1"] = cfg
	failAt = http.MethodDelete
	err = c.DeleteConfigItem(ctx, ConfigComponentAutomation, "a1")
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("DeleteConfigItem(error) = %v, want HTTP 500", err)
	}
	if strings.Contains(err.Error(), secretConfig) {
		t.Errorf("delete error leaked config: %v", err)
	}
	failAt = ""
	// POST validation error is surfaced without echoing the configuration.
	items["a1"] = cfg
	failAt = http.MethodPost
	err = c.SaveConfigItem(ctx, ConfigComponentAutomation, "a1", json.RawMessage(`{"alias":"`+secretConfig+`"}`))
	if err == nil || !strings.Contains(err.Error(), "cannot save Home Assistant automation config") {
		t.Fatalf("SaveConfigItem(error) = %v", err)
	}
	if strings.Contains(err.Error(), secretConfig) {
		t.Errorf("save error leaked config: %v", err)
	}
}

func TestPrepareConfigItemAndNormalization(t *testing.T) {
	// Automation inserts id when absent and rejects a conflicting id.
	prepared, err := PrepareConfigItem(ConfigComponentAutomation, "moon", json.RawMessage(`{"alias":"Moon","trigger":[{"trigger":"state"}],"action":[{"service":"light.turn_on"}]}`))
	if err != nil {
		t.Fatalf("PrepareConfigItem() error: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(prepared, &obj); err != nil {
		t.Fatalf("decode prepared: %v", err)
	}
	if obj["id"] != "moon" {
		t.Errorf("prepared id = %v, want moon", obj["id"])
	}
	if _, err := PrepareConfigItem(ConfigComponentAutomation, "moon", json.RawMessage(`{"id":"sun"}`)); err == nil {
		t.Errorf("PrepareConfigItem(conflicting id) error = nil, want error")
	}
	if _, err := PrepareConfigItem(ConfigComponentAutomation, "moon", json.RawMessage(`{"id":5}`)); err == nil {
		t.Errorf("PrepareConfigItem(non-string id) error = nil, want error")
	}
	if _, err := PrepareConfigItem(ConfigComponentScript, "s", json.RawMessage(`[]`)); err == nil {
		t.Errorf("PrepareConfigItem(array) error = nil, want error")
	}
	// Script does not get an injected id.
	script, err := PrepareConfigItem(ConfigComponentScript, "s", json.RawMessage(`{"sequence":[]}`))
	if err != nil {
		t.Fatalf("PrepareConfigItem(script) error: %v", err)
	}
	var scriptObj map[string]any
	if err := json.Unmarshal(script, &scriptObj); err != nil {
		t.Fatalf("decode script: %v", err)
	}
	if _, hasID := scriptObj["id"]; hasID {
		t.Errorf("script config got injected id: %s", script)
	}
	// Scene inserts id too.
	scene, err := PrepareConfigItem(ConfigComponentScene, "light_off", json.RawMessage(`{"name":"Off","entities":{}}`))
	if err != nil {
		t.Fatalf("PrepareConfigItem(scene) error: %v", err)
	}
	if !strings.Contains(string(scene), `"id":"light_off"`) {
		t.Errorf("scene prepared = %s, want id", scene)
	}

	desired := json.RawMessage(`{"id":"moon","alias":"Moon","trigger":[{"trigger":"state"}],"action":[{"service":"light.turn_on","target":{"entity_id":"light.kitchen"}}]}`)
	observed := json.RawMessage(`{"actions":[{"target":{"entity_id":"light.kitchen"},"action":"light.turn_on"}],"triggers":[{"trigger":"state"}],"alias":"Moon","id":"moon"}`)
	equal, err := ConfigJSONEqual(ConfigComponentAutomation, desired, observed)
	if err != nil || !equal {
		t.Fatalf("ConfigJSONEqual(automation legacy keys) = %v, %v; want true", equal, err)
	}
	scriptDesired := json.RawMessage(`{"sequence":[{"service":"light.turn_on","target":{"entity_id":"light.kitchen"}}]}`)
	scriptObserved := json.RawMessage(`{"sequence":[{"action":"light.turn_on","target":{"entity_id":"light.kitchen"}}]}`)
	equal, err = ConfigJSONEqual(ConfigComponentScript, scriptDesired, scriptObserved)
	if err != nil || !equal {
		t.Fatalf("ConfigJSONEqual(script service/action) = %v, %v; want true", equal, err)
	}
	// A real change is still drift.
	equal, err = ConfigJSONEqual(ConfigComponentAutomation, desired, json.RawMessage(`{"id":"moon","alias":"Moon two","triggers":[],"actions":[]}`))
	if err != nil || equal {
		t.Fatalf("ConfigJSONEqual(changed) = %v, %v; want false", equal, err)
	}
	// Both old and new keys present are not silently merged.
	equal, err = ConfigJSONEqual(ConfigComponentAutomation, json.RawMessage(`{"trigger":[],"triggers":[]}`), json.RawMessage(`{"triggers":[]}`))
	if err != nil || equal {
		t.Fatalf("ConfigJSONEqual(ambiguous keys) = %v, %v; want false", equal, err)
	}
	// Scene does not apply automation renames.
	equal, err = ConfigJSONEqual(ConfigComponentScene, json.RawMessage(`{"name":"a","entities":{"light.x":{"state":"on"}}}`), json.RawMessage(`{"name":"a","entities":{"light.x":{"state":"on"}}}`))
	if err != nil || !equal {
		t.Fatalf("ConfigJSONEqual(scene) = %v, %v; want true", equal, err)
	}
	if _, err := NormalizeConfigJSON(ConfigComponentScene, json.RawMessage(`not-json`)); err == nil {
		t.Errorf("NormalizeConfigJSON(invalid) error = nil, want error")
	}
}

func TestPersonClientMethods(t *testing.T) {
	var (
		mu     sync.Mutex
		cmds   []map[string]any
		fields = map[string]any{"id": "alice", "name": "Alice", "user_id": nil, "device_trackers": []string{}}
	)
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "person/list":
			return wsReply{Result: map[string]any{
				"storage": []map[string]any{fields},
				"config":  []map[string]any{{"id": "yaml", "name": "YAML", "user_id": nil, "device_trackers": []string{}}},
			}}
		case "person/create":
			return wsReply{Result: map[string]any{
				"id": "alice", "name": cmd["name"], "user_id": cmd["user_id"], "device_trackers": cmd["device_trackers"],
			}}
		case "person/update":
			return wsReply{Result: map[string]any{
				"id": cmd["person_id"], "name": cmd["name"], "user_id": cmd["user_id"], "device_trackers": cmd["device_trackers"],
			}}
		case "person/delete":
			if cmd["person_id"] == "gone" {
				return wsReply{ErrCode: "not_found", ErrMsg: "Person not found"}
			}
			return wsReply{Result: nil}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	list, err := c.ListPersons(ctx)
	if err != nil || len(list.Storage) != 1 || len(list.Config) != 1 || list.Storage[0].ID != "alice" || list.Config[0].ID != "yaml" {
		t.Fatalf("ListPersons() = %+v, %v", list, err)
	}
	uid := "u1"
	trackers := []string{"device_tracker.phone"}
	created, err := c.CreatePerson(ctx, PersonFields{Name: "Alice", UserID: &uid, DeviceTrackers: trackers})
	if err != nil || created.ID != "alice" {
		t.Fatalf("CreatePerson() = %+v, %v", created, err)
	}
	createCmd := commandsOfType(cmds, "person/create")[0]
	if createCmd["name"] != "Alice" || createCmd["user_id"] != "u1" || createCmd["user_id"] == nil {
		t.Errorf("create params = %v", createCmd)
	}
	if tr, ok := createCmd["device_trackers"].([]any); !ok || len(tr) != 1 || tr[0] != "device_tracker.phone" {
		t.Errorf("create device_trackers = %v", createCmd["device_trackers"])
	}

	updated, err := c.UpdatePerson(ctx, "alice", PersonFields{Name: "Alice Two"})
	if err != nil || updated.Name != "Alice Two" {
		t.Fatalf("UpdatePerson() = %+v, %v", updated, err)
	}
	updateCmd := commandsOfType(cmds, "person/update")[0]
	if updateCmd["person_id"] != "alice" || updateCmd["name"] != "Alice Two" {
		t.Errorf("update params = %v", updateCmd)
	}
	if v, has := updateCmd["user_id"]; !has || v != nil {
		t.Errorf("update user_id = %v (has=%v), want explicit null", v, has)
	}
	if tr, ok := updateCmd["device_trackers"].([]any); !ok || len(tr) != 0 {
		t.Errorf("update device_trackers = %v, want empty list", updateCmd["device_trackers"])
	}
	if _, has := updateCmd["picture"]; has {
		t.Errorf("update sent unmanaged picture: %v", updateCmd["picture"])
	}

	if err := c.DeletePerson(ctx, "alice"); err != nil {
		t.Errorf("DeletePerson() error: %v", err)
	}
	if err := c.DeletePerson(ctx, "gone"); err != nil {
		t.Errorf("DeletePerson(missing) error: %v", err)
	}
}

func TestLabelMatchHelpers(t *testing.T) {
	in := []string{"a", "b"}
	added := AddLabel(in, "c")
	if strings.Join(in, ",") != "a,b" || strings.Join(added, ",") != "a,b,c" {
		t.Errorf("AddLabel = %v (input mutated? %v)", added, in)
	}
	if again := AddLabel(added, "b"); strings.Join(again, ",") != "a,b,c" {
		t.Errorf("AddLabel(existing) = %v", again)
	}
	removed := RemoveLabel([]string{"a", "b", "a", "c"}, "a")
	if strings.Join(removed, ",") != "b,c" {
		t.Errorf("RemoveLabel = %v, want b,c", removed)
	}
	if empty := RemoveLabel(nil, "x"); len(empty) != 0 {
		t.Errorf("RemoveLabel(nil) = %v", empty)
	}
}

func TestLovelaceDashboardClientMethods(t *testing.T) {
	var (
		mu            sync.Mutex
		cmds          []map[string]any
		configs       = map[string]map[string]any{}
		dashboards    = map[string]map[string]any{"my-dash": {"id": "my-dash", "url_path": "my-dash", "title": "My", "show_in_sidebar": true, "require_admin": false, "mode": "storage"}}
		deleteMissing = false
	)
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "lovelace/info":
			return wsReply{Result: map[string]any{"resource_mode": "storage"}}
		case "lovelace/dashboards/list":
			out := []map[string]any{}
			for _, d := range dashboards {
				out = append(out, d)
			}
			out = append(out, map[string]any{"url_path": "yaml-dash", "title": "Yaml", "show_in_sidebar": true, "require_admin": false, "mode": "yaml"})
			return wsReply{Result: out}
		case "lovelace/dashboards/create":
			if cmd["url_path"] == "bad" {
				return wsReply{ErrCode: "invalid_format", ErrMsg: "Url path needs to contain a hyphen (-)"}
			}
			entry := map[string]any{"id": cmd["url_path"], "url_path": cmd["url_path"], "title": cmd["title"], "show_in_sidebar": true, "require_admin": false, "mode": "storage"}
			if v, ok := cmd["icon"]; ok {
				entry["icon"] = v
			}
			if v, ok := cmd["show_in_sidebar"]; ok {
				entry["show_in_sidebar"] = v
			}
			if v, ok := cmd["require_admin"]; ok {
				entry["require_admin"] = v
			}
			dashboards[cmd["url_path"].(string)] = entry
			return wsReply{Result: entry}
		case "lovelace/dashboards/update":
			id := cmd["dashboard_id"].(string)
			entry, ok := dashboards[id]
			if !ok || deleteMissing {
				return wsReply{ErrCode: "not_found", ErrMsg: "Unable to find dashboard_id"}
			}
			entry = map[string]any{}
			for k, v := range dashboards[id] {
				entry[k] = v
			}
			entry["title"] = cmd["title"]
			if v, has := cmd["icon"]; has {
				if v == nil {
					delete(entry, "icon")
				} else {
					entry["icon"] = v
				}
			}
			if v, has := cmd["show_in_sidebar"]; has {
				entry["show_in_sidebar"] = v
			}
			if v, has := cmd["require_admin"]; has {
				entry["require_admin"] = v
			}
			dashboards[id] = entry
			return wsReply{Result: entry}
		case "lovelace/dashboards/delete":
			id := cmd["dashboard_id"].(string)
			if _, ok := dashboards[id]; !ok {
				return wsReply{ErrCode: "not_found", ErrMsg: "Unable to find dashboard_id"}
			}
			delete(dashboards, id)
			delete(configs, id)
			return wsReply{Result: nil}
		case "lovelace/config":
			path := cmd["url_path"].(string)
			cfg, ok := configs[path]
			if !ok {
				return wsReply{ErrCode: "config_not_found", ErrMsg: "No config found."}
			}
			return wsReply{Result: cfg}
		case "lovelace/config/save":
			path := cmd["url_path"].(string)
			cfg, ok := cmd["config"].(map[string]any)
			if !ok {
				return wsReply{ErrCode: "invalid_format", ErrMsg: "config must be object"}
			}
			configs[path] = cfg
			return wsReply{Result: nil}
		case "lovelace/config/delete":
			path := cmd["url_path"].(string)
			if _, ok := configs[path]; !ok {
				return wsReply{ErrCode: "config_not_found", ErrMsg: "No config found."}
			}
			delete(configs, path)
			return wsReply{Result: nil}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	mode, err := c.GetLovelaceInfo(ctx)
	if err != nil || mode != "storage" {
		t.Fatalf("GetLovelaceInfo() = %q, %v", mode, err)
	}
	list, err := c.ListDashboards(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListDashboards() = %+v, %v", list, err)
	}
	trueVal := true
	icon := "mdi:view-dashboard"
	created, err := c.CreateDashboard(ctx, DashboardFields{URLPath: "new-dash", Title: "New", Icon: &icon, ShowInSidebar: &trueVal})
	if err != nil || created.URLPath != "new-dash" {
		t.Fatalf("CreateDashboard() = %+v, %v", created, err)
	}
	createCmd := commandsOfType(cmds, "lovelace/dashboards/create")[0]
	if createCmd["url_path"] != "new-dash" || createCmd["title"] != "New" || createCmd["icon"] != "mdi:view-dashboard" || createCmd["show_in_sidebar"] != true {
		t.Errorf("create dashboard params = %v", createCmd)
	}
	if _, has := createCmd["require_admin"]; has {
		t.Errorf("create sent nil require_admin: %v", createCmd)
	}
	if _, err := c.CreateDashboard(ctx, DashboardFields{URLPath: "bad", Title: "Bad"}); err == nil || !strings.Contains(err.Error(), "hyphen") {
		t.Fatalf("CreateDashboard(single word) error = %v, want hyphen error", err)
	}

	updated, err := c.UpdateDashboard(ctx, "new-dash", DashboardUpdate{Title: "Renamed", Icon: &OptionalString{}, ShowInSidebar: &trueVal, RequireAdmin: &trueVal})
	if err != nil || updated.Title != "Renamed" || updated.RequireAdmin != true || updated.Icon != nil {
		t.Fatalf("UpdateDashboard() = %+v, %v", updated, err)
	}
	updateCmd := commandsOfType(cmds, "lovelace/dashboards/update")[0]
	if v, has := updateCmd["icon"]; !has || v != nil {
		t.Errorf("update icon = %v (has=%v), want explicit null", v, has)
	}
	// Setting a non-empty icon sends the string via OptionalString.
	icon2 := "mdi:star"
	if _, err := c.UpdateDashboard(ctx, "new-dash", DashboardUpdate{Title: "Renamed", Icon: &OptionalString{Value: &icon2}}); err != nil {
		t.Fatalf("UpdateDashboard(icon) error: %v", err)
	}
	updates := commandsOfType(cmds, "lovelace/dashboards/update")
	if updates[1]["icon"] != "mdi:star" {
		t.Errorf("update icon = %v, want mdi:star", updates[1]["icon"])
	}

	if raw, found, err := c.GetDashboardConfig(ctx, "new-dash"); err != nil || found || raw != nil {
		t.Fatalf("GetDashboardConfig(no config) = %q, %v, %v; want absent", raw, found, err)
	}
	if err := c.SaveDashboardConfig(ctx, "new-dash", []byte(`{"views":[]}`)); err != nil {
		t.Fatalf("SaveDashboardConfig() error: %v", err)
	}
	saveCmd := commandsOfType(cmds, "lovelace/config/save")[0]
	if saveCmd["url_path"] != "new-dash" || saveCmd["config"] == nil {
		t.Errorf("save config params = %v", saveCmd)
	}
	raw, found, err := c.GetDashboardConfig(ctx, "new-dash")
	if err != nil || !found || !strings.Contains(string(raw), `"views"`) {
		t.Fatalf("GetDashboardConfig() = %s, %v, %v", raw, found, err)
	}
	if err := c.DeleteDashboardConfig(ctx, "new-dash"); err != nil {
		t.Errorf("DeleteDashboardConfig() error: %v", err)
	}
	if err := c.DeleteDashboardConfig(ctx, "new-dash"); err != nil {
		t.Errorf("DeleteDashboardConfig(missing) error: %v", err)
	}
	if err := c.DeleteDashboard(ctx, "new-dash"); err != nil {
		t.Fatalf("DeleteDashboard() error: %v", err)
	}
	if err := c.DeleteDashboard(ctx, "missing-dash"); err != nil {
		t.Errorf("DeleteDashboard(missing) error: %v", err)
	}
}

func TestLovelaceResourceClientMethods(t *testing.T) {
	var (
		mu        sync.Mutex
		cmds      []map[string]any
		resources = map[string]map[string]any{"r1": {"id": "r1", "url": "/local/a.js", "type": "module"}}
	)
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "lovelace/resources/list":
			out := []map[string]any{}
			for _, r := range resources {
				out = append(out, r)
			}
			return wsReply{Result: out}
		case "lovelace/resources/create":
			// Contract verified in HA 2026.12: request uses res_type; response uses type.
			if cmd["res_type"] != "js" && cmd["res_type"] != "css" && cmd["res_type"] != "module" && cmd["res_type"] != "html" {
				return wsReply{ErrCode: "invalid_format", ErrMsg: "Invalid res_type"}
			}
			entry := map[string]any{"id": "r2", "url": cmd["url"], "type": cmd["res_type"]}
			resources["r2"] = entry
			return wsReply{Result: entry}
		case "lovelace/resources/update":
			id := cmd["resource_id"].(string)
			entry, ok := resources[id]
			if !ok {
				return wsReply{ErrCode: "not_found", ErrMsg: "Unable to find resource_id"}
			}
			if v, ok := cmd["res_type"]; ok {
				entry["type"] = v
			}
			if v, ok := cmd["url"]; ok {
				entry["url"] = v
			}
			return wsReply{Result: entry}
		case "lovelace/resources/delete":
			id := cmd["resource_id"].(string)
			if _, ok := resources[id]; !ok {
				return wsReply{ErrCode: "not_found", ErrMsg: "Unable to find resource_id"}
			}
			delete(resources, id)
			return wsReply{Result: nil}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	list, err := c.ListLovelaceResources(ctx)
	if err != nil || len(list) != 1 || list[0].ID != "r1" {
		t.Fatalf("ListLovelaceResources() = %+v, %v", list, err)
	}
	created, err := c.CreateLovelaceResource(ctx, LovelaceResourceFields{URL: "/local/b.js", ResType: "js"})
	if err != nil || created.ID != "r2" || created.Type != "js" {
		t.Fatalf("CreateLovelaceResource() = %+v, %v", created, err)
	}
	createCmd := commandsOfType(cmds, "lovelace/resources/create")[0]
	if createCmd["res_type"] != "js" || createCmd["url"] != "/local/b.js" {
		t.Errorf("create resource params = %v", createCmd)
	}
	updated, err := c.UpdateLovelaceResource(ctx, "r2", LovelaceResourceFields{URL: "/local/b.css", ResType: "css"})
	if err != nil || updated.URL != "/local/b.css" || updated.Type != "css" {
		t.Fatalf("UpdateLovelaceResource() = %+v, %v", updated, err)
	}
	updateCmd := commandsOfType(cmds, "lovelace/resources/update")[0]
	if updateCmd["resource_id"] != "r2" || updateCmd["res_type"] != "css" || updateCmd["url"] != "/local/b.css" {
		t.Errorf("update resource params = %v", updateCmd)
	}
	if err := c.DeleteLovelaceResource(ctx, "r2"); err != nil {
		t.Errorf("DeleteLovelaceResource() error: %v", err)
	}
	if err := c.DeleteLovelaceResource(ctx, "gone"); err != nil {
		t.Errorf("DeleteLovelaceResource(missing) error: %v", err)
	}
}

func TestEnergyPreferencesClientMethods(t *testing.T) {
	var (
		mu     sync.Mutex
		cmds   []map[string]any
		prefs  map[string]any
		noData = true
	)
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "energy/get_prefs":
			if noData {
				return wsReply{ErrCode: "not_found", ErrMsg: "No prefs"}
			}
			return wsReply{Result: prefs}
		case "energy/save_prefs":
			if noData {
				prefs = map[string]any{
					"energy_sources": []any{}, "device_consumption": []any{},
					"device_consumption_water": []any{}, "device_consumption_gas": []any{},
				}
				noData = false
			}
			for _, key := range []string{"energy_sources", "device_consumption", "device_consumption_water", "device_consumption_gas"} {
				if v, ok := cmd[key]; ok {
					prefs[key] = v
				}
			}
			return wsReply{Result: prefs}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	if _, err := c.GetEnergyPreferences(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetEnergyPreferences(no prefs) error = %v, want ErrNotFound", err)
	}
	// Saving only one field omits the other keys from the command.
	saved, err := c.SaveEnergyPreferences(ctx, EnergyPreferencesUpdate{
		EnergySources: json.RawMessage(`[{"type":"grid","stat_energy_from":"sensor.grid"}]`),
	})
	if err != nil {
		t.Fatalf("SaveEnergyPreferences() error: %v", err)
	}
	if len(saved) != 4 {
		t.Fatalf("saved prefs = %v, want 4 keys", saved)
	}
	saveCmd := commandsOfType(cmds, "energy/save_prefs")[0]
	if _, ok := saveCmd["energy_sources"]; !ok {
		t.Errorf("save command missing energy_sources: %v", saveCmd)
	}
	for _, key := range []string{"device_consumption", "device_consumption_water", "device_consumption_gas"} {
		if _, ok := saveCmd[key]; ok {
			t.Errorf("save command unexpectedly sent omitted %s: %v", key, saveCmd)
		}
	}
	got, err := c.GetEnergyPreferences(ctx)
	if err != nil {
		t.Fatalf("GetEnergyPreferences() error: %v", err)
	}
	if len(got["energy_sources"]) == 0 {
		t.Errorf("energy_sources empty: %s", got["energy_sources"])
	}
	// Explicit empty array is sent to clear a managed field.
	empty := json.RawMessage(`[]`)
	if _, err := c.SaveEnergyPreferences(ctx, EnergyPreferencesUpdate{DeviceConsumption: empty}); err != nil {
		t.Fatalf("SaveEnergyPreferences(empty array) error: %v", err)
	}
	saveCmds := commandsOfType(cmds, "energy/save_prefs")
	last := saveCmds[len(saveCmds)-1]
	if v, ok := last["device_consumption"]; !ok || v == nil {
		t.Errorf("save command missing explicit empty device_consumption: %v", last)
	}
	if arr, ok := last["device_consumption"].([]any); !ok || len(arr) != 0 {
		t.Errorf("device_consumption = %v, want []", last["device_consumption"])
	}
}

func TestGetDeviceClientMethod(t *testing.T) {
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		if cmd["type"] != "config/device_registry/list" {
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
		return wsReply{Result: []map[string]any{
			{"id": "dev-1", "name": "Hall", "labels": []string{"l1"}, "disabled_by": nil},
			{"id": "dev-2", "name": "Kitchen", "labels": []string{}, "disabled_by": nil},
		}}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()
	dev, ok, err := c.GetDevice(ctx, "dev-1")
	if err != nil || !ok || dev == nil || dev.Name != "Hall" || len(dev.Labels) != 1 || dev.Labels[0] != "l1" {
		t.Fatalf("GetDevice(found) = %+v, %v, %v", dev, ok, err)
	}
	// Mutating the returned labels must not alias the client result.
	dev.Labels[0] = "changed"
	dev2, ok, err := c.GetDevice(ctx, "dev-1")
	if err != nil || !ok || dev2.Labels[0] != "l1" {
		t.Fatalf("GetDevice(second) = %+v, %v, %v", dev2, ok, err)
	}
	if dev, ok, err := c.GetDevice(ctx, "missing"); err != nil || ok || dev != nil {
		t.Fatalf("GetDevice(missing) = %+v, %v, %v; want nil, false, nil", dev, ok, err)
	}
}

func TestConfigItemPathEscapesOnce(t *testing.T) {
	var gotPath string
	c := newRESTClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeREST(t, w, 404, map[string]string{"message": "Resource not found"})
	}))
	if _, _, err := c.GetConfigItem(context.Background(), ConfigComponentAutomation, "my automation"); err != nil {
		t.Fatalf("GetConfigItem() error: %v", err)
	}
	if gotPath != "/api/config/automation/config/my automation" {
		t.Errorf("path = %q, want single-escaped config key decoded as %q", gotPath, "/api/config/automation/config/my automation")
	}
}
