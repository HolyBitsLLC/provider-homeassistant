package ha

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEntityRegistryClientMethods(t *testing.T) {
	var mu sync.Mutex
	var cmds []map[string]any
	entry := map[string]any{
		"entity_id": "light.kitchen", "id": "ent-1", "platform": "hue",
		"original_name": "Kitchen Light", "name": "Counter", "icon": "mdi:lamp",
		"area_id": "kitchen", "labels": []string{"l1"}, "hidden_by": "user",
		"disabled_by": nil, "aliases": []any{"counter", nil},
	}
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "config/entity_registry/get":
			if cmd["entity_id"] == "light.missing" {
				return wsReply{ErrCode: "not_found", ErrMsg: "Entity not found"}
			}
			return wsReply{Result: entry}
		case "config/entity_registry/list":
			return wsReply{Result: []map[string]any{entry}}
		case "config/entity_registry/update":
			return wsReply{Result: map[string]any{"entity_entry": entry, "require_restart": false}}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	got, err := c.GetEntityRegistryEntry(ctx, "light.kitchen")
	if err != nil {
		t.Fatalf("GetEntityRegistryEntry() error: %v", err)
	}
	if got.ID != "ent-1" || got.Platform != "hue" || got.OriginalName != "Kitchen Light" || got.Name == nil || *got.Name != "Counter" ||
		!StringPtrEqual(got.HiddenBy, strPtrHA("user")) || got.DisabledBy != nil {
		t.Errorf("entry = %+v", got)
	}
	if aliases := got.ObservedAliases(); len(aliases) != 2 || aliases[0] != "counter" || aliases[1] != "" {
		t.Errorf("ObservedAliases() = %v", aliases)
	}
	if _, err := c.GetEntityRegistryEntry(ctx, "light.missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetEntityRegistryEntry(missing) error = %v, want ErrNotFound", err)
	}
	entries, err := c.ListEntityRegistryEntries(ctx)
	if err != nil || len(entries) != 1 || entries[0].EntityID != "light.kitchen" {
		t.Fatalf("ListEntityRegistryEntries() = %+v, %v", entries, err)
	}

	clear := ""
	labels := []string{}
	aliases := []string{"counter"}
	hidden := false
	updated, err := c.UpdateEntityRegistryEntry(ctx, "light.kitchen", EntityRegistryUpdate{
		Icon:     &OptionalString{Value: &clear},
		AreaID:   &OptionalString{},
		Labels:   &labels,
		Aliases:  &aliases,
		Hidden:   &hidden,
		Disabled: boolPtrHA(true),
	})
	if err != nil || updated.ID != "ent-1" {
		t.Fatalf("UpdateEntityRegistryEntry() = %+v, %v", updated, err)
	}
	upd := cmds[len(cmds)-1]
	if upd["entity_id"] != "light.kitchen" {
		t.Errorf("update entity_id = %v", upd["entity_id"])
	}
	if v, has := upd["name"]; has {
		t.Errorf("update sent unmanaged name: %v", v)
	}
	if v, ok := upd["icon"].(string); !ok || v != "" {
		t.Errorf("update icon = %v, want empty string", upd["icon"])
	}
	if v, has := upd["area_id"]; !has || v != nil {
		t.Errorf("update area_id = %v (has=%v), want explicit null", v, has)
	}
	if labels, ok := upd["labels"].([]any); !ok || len(labels) != 0 {
		t.Errorf("update labels = %v, want empty list", upd["labels"])
	}
	if aliases, ok := upd["aliases"].([]any); !ok || len(aliases) != 1 || aliases[0] != "counter" {
		t.Errorf("update aliases = %v", upd["aliases"])
	}
	if v, has := upd["hidden_by"]; !has || v != nil {
		t.Errorf("update hidden_by = %v (has=%v), want explicit null", v, has)
	}
	if upd["disabled_by"] != "user" {
		t.Errorf("update disabled_by = %v, want user", upd["disabled_by"])
	}
}

func TestDeviceFloorLabelExposeClientMethods(t *testing.T) {
	var mu sync.Mutex
	var cmds []map[string]any
	floors := []map[string]any{{"floor_id": "ground", "name": "Ground", "aliases": []string{}, "icon": nil, "level": float64(0)}}
	labels := []map[string]any{{"label_id": "l1", "name": "Important", "color": nil, "description": nil, "icon": nil}}
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "config/device_registry/list":
			return wsReply{Result: []map[string]any{{
				"id": "dev-1", "name": "Hall Sensor", "name_by_user": nil, "area_id": "hall",
				"labels": []string{}, "disabled_by": nil,
			}}}
		case "config/device_registry/update":
			return wsReply{Result: map[string]any{
				"id": "dev-1", "name": "Hall Sensor", "name_by_user": cmd["name_by_user"], "area_id": cmd["area_id"],
				"labels": []string{}, "disabled_by": cmd["disabled_by"],
			}}
		case "config/floor_registry/list":
			return wsReply{Result: floors}
		case "config/floor_registry/create":
			return wsReply{Result: map[string]any{"floor_id": "first", "name": cmd["name"], "aliases": cmd["aliases"], "icon": cmd["icon"], "level": cmd["level"]}}
		case "config/floor_registry/update":
			return wsReply{Result: map[string]any{"floor_id": "first", "name": cmd["name"], "aliases": cmd["aliases"], "icon": cmd["icon"], "level": cmd["level"]}}
		case "config/floor_registry/delete":
			if cmd["floor_id"] == "gone" {
				floors = nil
				return wsReply{ErrCode: "invalid_info", ErrMsg: "Floor ID doesn't exist"}
			}
			return wsReply{Result: nil}
		case "config/label_registry/list":
			return wsReply{Result: labels}
		case "config/label_registry/create":
			return wsReply{Result: map[string]any{"label_id": "l2", "name": cmd["name"], "color": cmd["color"], "description": cmd["description"], "icon": cmd["icon"]}}
		case "config/label_registry/update":
			return wsReply{Result: map[string]any{"label_id": "l1", "name": cmd["name"], "color": cmd["color"], "description": cmd["description"], "icon": cmd["icon"]}}
		case "config/label_registry/delete":
			if cmd["label_id"] == "gone" {
				labels = nil
				return wsReply{ErrCode: "invalid_info", ErrMsg: "Label ID doesn't exist"}
			}
			return wsReply{Result: nil}
		case "homeassistant/expose_new_entities/get":
			if cmd["assistant"] == "cloud.alexa" {
				return wsReply{Result: map[string]any{"expose_new": true}}
			}
			return wsReply{Result: map[string]any{"expose_new": false}}
		case "homeassistant/expose_new_entities/set":
			if cmd["assistant"] == "bad" {
				return wsReply{ErrCode: "invalid_format", ErrMsg: "Invalid assistant"}
			}
			return wsReply{Result: nil}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	// Devices.
	devices, err := c.ListDevices(ctx)
	if err != nil || len(devices) != 1 || devices[0].ID != "dev-1" || devices[0].Name != "Hall Sensor" {
		t.Fatalf("ListDevices() = %+v, %v", devices, err)
	}
	area := "office"
	labelsPatch := []string{"a"}
	dev, err := c.UpdateDevice(ctx, "dev-1", DeviceUpdate{AreaID: &OptionalString{Value: &area}, Labels: &labelsPatch, Disabled: boolPtrHA(false)})
	if err != nil || dev.ID != "dev-1" {
		t.Fatalf("UpdateDevice() = %+v, %v", dev, err)
	}
	devCmd := cmds[len(cmds)-1]
	if _, has := devCmd["name_by_user"]; has {
		t.Errorf("device update sent unmanaged name_by_user")
	}
	if devCmd["area_id"] != "office" || devCmd["disabled_by"] != nil {
		t.Errorf("device update params = %v", devCmd)
	}

	// Floors.
	level := 1
	icon := "mdi:home-floor-1"
	created, err := c.CreateFloor(ctx, FloorFields{Name: "First", Aliases: []string{"One"}, Icon: &icon, Level: &level})
	if err != nil || created.FloorID != "first" {
		t.Fatalf("CreateFloor() = %+v, %v", created, err)
	}
	createFloorCmd := cmds[len(cmds)-1]
	if createFloorCmd["name"] != "First" || createFloorCmd["level"] != float64(1) {
		t.Errorf("create floor params = %v", createFloorCmd)
	}
	if len(floors) != 1 {
		t.Fatalf("floors mock count = %d", len(floors))
	}
	updatedFloor, err := c.UpdateFloor(ctx, "first", FloorFields{Name: "First Renamed"})
	if err != nil || updatedFloor.Name != "First Renamed" {
		t.Fatalf("UpdateFloor() = %+v, %v", updatedFloor, err)
	}
	updFloorCmd := cmds[len(cmds)-1]
	if v, has := updFloorCmd["icon"]; !has || v != nil {
		t.Errorf("update floor icon = %v (has=%v), want explicit null", v, has)
	}
	floorsList, err := c.ListFloors(ctx)
	if err != nil || len(floorsList) != 1 {
		t.Fatalf("ListFloors() = %+v, %v", floorsList, err)
	}
	if err := c.DeleteFloor(ctx, "gone"); err != nil {
		t.Errorf("DeleteFloor(already gone) error = %v, want nil", err)
	}

	// Labels.
	desc := "desc"
	color := "#ff0000"
	label, err := c.CreateLabel(ctx, LabelFields{Name: "New", Color: &color, Description: &desc})
	if err != nil || label.LabelID != "l2" {
		t.Fatalf("CreateLabel() = %+v, %v", label, err)
	}
	createLabelCmd := cmds[len(cmds)-1]
	if createLabelCmd["color"] != "#ff0000" || createLabelCmd["description"] != "desc" {
		t.Errorf("create label params = %v", createLabelCmd)
	}
	updatedLabel, err := c.UpdateLabel(ctx, "l1", LabelFields{Name: "Renamed"})
	if err != nil || updatedLabel.Name != "Renamed" {
		t.Fatalf("UpdateLabel() = %+v, %v", updatedLabel, err)
	}
	updLabelCmd := cmds[len(cmds)-1]
	if v, has := updLabelCmd["color"]; !has || v != nil {
		t.Errorf("update label color = %v (has=%v), want explicit null", v, has)
	}
	labelsList, err := c.ListLabels(ctx)
	if err != nil || len(labelsList) != 1 {
		t.Fatalf("ListLabels() = %+v, %v", labelsList, err)
	}
	if err := c.DeleteLabel(ctx, "gone"); err != nil {
		t.Errorf("DeleteLabel(already gone) error = %v, want nil", err)
	}

	// Expose new entities.
	exposeNew, err := c.GetExposeNewEntities(ctx, "cloud.alexa")
	if err != nil || !exposeNew {
		t.Fatalf("GetExposeNewEntities(alexa) = %v, %v; want true", exposeNew, err)
	}
	exposeNew, err = c.GetExposeNewEntities(ctx, "conversation")
	if err != nil || exposeNew {
		t.Fatalf("GetExposeNewEntities(conversation) = %v, %v; want false", exposeNew, err)
	}
	if err := c.SetExposeNewEntities(ctx, "conversation", true); err != nil {
		t.Fatalf("SetExposeNewEntities() error: %v", err)
	}
	if cmd := cmds[len(cmds)-1]; cmd["assistant"] != "conversation" || cmd["expose_new"] != true {
		t.Errorf("set expose params = %v", cmd)
	}
	if err := c.SetExposeNewEntities(ctx, "bad", true); err == nil || !strings.Contains(err.Error(), "Invalid assistant") {
		t.Errorf("SetExposeNewEntities(bad) error = %v, want HA error", err)
	}
}

func strPtrHA(s string) *string { return &s }
func boolPtrHA(b bool) *bool    { return &b }
