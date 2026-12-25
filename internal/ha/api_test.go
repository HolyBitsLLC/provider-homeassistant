package ha

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type wsReply struct {
	Result  any
	ErrCode string
	ErrMsg  string
}

func newCommandWSServer(t *testing.T, fn func(cmd map[string]any) wsReply) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var (
		mu   sync.Mutex
		cmds []map[string]any
	)
	srv := newWSServer(t, func(ctx context.Context, conn *websocket.Conn) {
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_required"})
		_ = readJSON(t, ctx, conn)
		writeJSON(t, ctx, conn, map[string]any{"type": "auth_ok"})
		cmd := readJSON(t, ctx, conn)
		mu.Lock()
		cmds = append(cmds, cmd)
		mu.Unlock()
		reply := fn(cmd)
		if reply.ErrCode != "" {
			writeJSON(t, ctx, conn, map[string]any{
				"id": cmd["id"], "type": "result", "success": false,
				"error": map[string]any{"code": reply.ErrCode, "message": reply.ErrMsg},
			})
			return
		}
		writeJSON(t, ctx, conn, map[string]any{"id": cmd["id"], "type": "result", "success": true, "result": reply.Result})
	})
	t.Cleanup(srv.Close)
	return srv, &cmds
}

func TestAssistPipelineClientMethods(t *testing.T) {
	server, cmds := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		switch cmd["type"] {
		case "assist_pipeline/pipeline/create":
			return wsReply{Result: map[string]any{
				"id": "01JABCDEF", "name": "Kitchen", "language": "en",
				"conversation_engine": "conversation.home_assistant", "conversation_language": "en",
				"stt_engine": "stt.whisper", "stt_language": "en", "tts_engine": nil, "tts_language": nil,
				"tts_voice": nil, "wake_word_entity": nil, "wake_word_id": nil, "prefer_local_intents": true,
			}}
		case "assist_pipeline/pipeline/list":
			return wsReply{Result: map[string]any{
				"pipelines": []map[string]any{{
					"id": "01JABCDEF", "name": "Kitchen", "language": "en",
					"conversation_engine": "conversation.home_assistant", "conversation_language": "en",
					"prefer_local_intents": true,
				}},
				"preferred_pipeline": "01JABCDEF",
			}}
		case "assist_pipeline/pipeline/update":
			return wsReply{Result: map[string]any{
				"id": "01JABCDEF", "name": "Den", "language": "en",
				"conversation_engine": "conversation.home_assistant", "conversation_language": "en",
				"prefer_local_intents": false,
			}}
		case "assist_pipeline/pipeline/delete":
			if cmd["pipeline_id"] == "preferred-id" {
				return wsReply{ErrCode: "not_allowed", ErrMsg: "Pipeline is preferred"}
			}
			if cmd["pipeline_id"] == "gone-id" {
				return wsReply{ErrCode: "not_found", ErrMsg: "not found"}
			}
			return wsReply{Result: nil}
		case "assist_pipeline/pipeline/set_preferred":
			return wsReply{Result: nil}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	stt := "stt.whisper"
	en := "en"
	prefer := true
	p, err := c.CreateAssistPipeline(ctx, AssistPipelineFields{
		Name: "Kitchen", Language: "en", ConversationEngine: "conversation.home_assistant", ConversationLanguage: "en",
		STTEngine: &stt, STTLanguage: &en, PreferLocalIntents: prefer,
	})
	if err != nil {
		t.Fatalf("CreateAssistPipeline() error: %v", err)
	}
	if p.ID != "01JABCDEF" {
		t.Errorf("pipeline id = %q", p.ID)
	}
	createCmd := (*cmds)[0]
	for _, field := range []string{"name", "language", "conversation_engine", "conversation_language", "stt_engine", "stt_language", "tts_engine", "tts_language", "tts_voice", "wake_word_entity", "wake_word_id", "prefer_local_intents"} {
		if _, ok := createCmd[field]; !ok {
			t.Errorf("create command missing field %q: %v", field, createCmd)
		}
	}
	if createCmd["tts_engine"] != nil {
		t.Errorf("tts_engine = %v, want nil", createCmd["tts_engine"])
	}
	if createCmd["prefer_local_intents"] != true {
		t.Errorf("prefer_local_intents = %v, want true", createCmd["prefer_local_intents"])
	}

	pipelines, preferred, err := c.ListAssistPipelines(ctx)
	if err != nil || len(pipelines) != 1 || preferred != "01JABCDEF" {
		t.Fatalf("ListAssistPipelines() = %v, %q, %v", pipelines, preferred, err)
	}

	updated, err := c.UpdateAssistPipeline(ctx, "01JABCDEF", AssistPipelineFields{
		Name: "Den", Language: "en", ConversationEngine: "conversation.home_assistant", ConversationLanguage: "en",
	})
	if err != nil || updated.Name != "Den" {
		t.Fatalf("UpdateAssistPipeline() = %v, %v", updated, err)
	}
	updateCmd := (*cmds)[2]
	if updateCmd["pipeline_id"] != "01JABCDEF" {
		t.Errorf("update pipeline_id = %v", updateCmd["pipeline_id"])
	}

	if err := c.DeleteAssistPipeline(ctx, "preferred-id"); !errors.Is(err, ErrPreferredPipeline) {
		t.Errorf("DeleteAssistPipeline(preferred) error = %v, want ErrPreferredPipeline", err)
	}
	if err := c.DeleteAssistPipeline(ctx, "gone-id"); err != nil {
		t.Errorf("DeleteAssistPipeline(not_found) error = %v, want nil", err)
	}
	if err := c.SetPreferredAssistPipeline(ctx, "01JABCDEF"); err != nil {
		t.Errorf("SetPreferredAssistPipeline() error: %v", err)
	}
}

func TestUserClientMethods(t *testing.T) {
	var mu sync.Mutex
	var cmds []map[string]any
	var nextResult any
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		cmds = append(cmds, cmd)
		result := nextResult
		mu.Unlock()
		switch cmd["type"] {
		case "config/auth/delete":
			return wsReply{Result: nil}
		case "config/auth/list":
			return wsReply{Result: []map[string]any{{
				"id": "u1", "username": "hermes", "name": "Hermes", "is_active": true, "local_only": true,
				"group_ids": []string{"system-users"}, "credentials": []map[string]any{{"type": "homeassistant"}},
			}}}
		}
		return wsReply{Result: result}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	setResult := func(v any) {
		mu.Lock()
		nextResult = v
		mu.Unlock()
	}

	setResult(map[string]any{"user": map[string]any{"id": "u1", "name": "Hermes", "group_ids": []string{"system-users"}}})
	u, err := c.CreateUser(ctx, "Hermes", []string{"system-users"}, true)
	if err != nil || u.ID != "u1" {
		t.Fatalf("CreateUser(user) = %+v, %v", u, err)
	}
	// Accept the alternate user_entry envelope shape as well.
	setResult(map[string]any{"user_entry": map[string]any{"id": "u2", "name": "Legacy"}})
	u, err = c.CreateUser(ctx, "Legacy", []string{"system-read-only"}, false)
	if err != nil || u.ID != "u2" {
		t.Fatalf("CreateUser(user_entry) = %+v, %v", u, err)
	}
	// Accept a bare id string.
	setResult("u3")
	u, err = c.CreateUser(ctx, "Bare", []string{"system-users"}, false)
	if err != nil || u.ID != "u3" {
		t.Fatalf("CreateUser(bare) = %+v, %v", u, err)
	}

	setResult(map[string]any{"user": map[string]any{"id": "u1", "name": "Hermes Two", "is_active": false, "group_ids": []string{"system-read-only"}}})
	u, err = c.UpdateUser(ctx, "u1", UserUpdateParams{Name: "Hermes Two", IsActive: false, GroupIDs: []string{"system-read-only"}, LocalOnly: true})
	if err != nil || u.Name != "Hermes Two" {
		t.Fatalf("UpdateUser() = %+v, %v", u, err)
	}

	users, err := c.ListUsers(ctx)
	if err != nil || len(users) != 1 || users[0].Username == nil || *users[0].Username != "hermes" || !users[0].HasPasswordLogin() {
		t.Fatalf("ListUsers() = %+v, %v", users, err)
	}

	if err := c.CreateHomeAssistantCredential(ctx, "u1", "hermes", "s3cret"); err != nil {
		t.Fatalf("CreateHomeAssistantCredential() error: %v", err)
	}
	if err := c.ChangeHomeAssistantUsername(ctx, "u1", "hermes2"); err != nil {
		t.Fatalf("ChangeHomeAssistantUsername() error: %v", err)
	}
	if err := c.ChangeHomeAssistantPassword(ctx, "u1", "new-s3cret"); err != nil {
		t.Fatalf("ChangeHomeAssistantPassword() error: %v", err)
	}
	if err := c.DeleteUser(ctx, "u1"); err != nil {
		t.Fatalf("DeleteUser() error: %v", err)
	}

	find := func(typ string) map[string]any {
		for _, cmd := range cmds {
			if cmd["type"] == typ {
				return cmd
			}
		}
		t.Fatalf("command %q not found", typ)
		return nil
	}
	if gid := find("config/auth/create")["group_ids"].([]any); len(gid) != 1 || gid[0] != "system-users" {
		t.Errorf("create group_ids = %v", gid)
	}
	if find("config/auth/create")["local_only"] != true {
		t.Errorf("create local_only not sent")
	}
	cred := find("config/auth_provider/homeassistant/create")
	if cred["username"] != "hermes" || cred["password"] != "s3cret" || cred["user_id"] != "u1" {
		t.Errorf("credential create params = %v", cred)
	}
	if find("config/auth_provider/homeassistant/admin_change_username")["username"] != "hermes2" {
		t.Errorf("change username params missing new username")
	}
	if find("config/auth_provider/homeassistant/admin_change_password")["password"] != "new-s3cret" {
		t.Errorf("change password params missing new password")
	}
}

func TestExposeAndAreaAndConfigEntryClientMethods(t *testing.T) {
	var mu sync.Mutex
	var cmds []map[string]any
	areas := []map[string]any{{"area_id": "kitchen", "name": "Kitchen", "aliases": []string{}, "labels": []string{}}}
	deleteFails := true
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch cmd["type"] {
		case "homeassistant/expose_entity/list":
			return wsReply{Result: map[string]any{"exposed_entities": map[string]any{"light.kitchen": map[string]any{"conversation": true}}}}
		case "homeassistant/expose_entity":
			return wsReply{Result: map[string]any{"changed_entity_ids": []string{"light.kitchen"}}}
		case "config/area_registry/list":
			return wsReply{Result: areas}
		case "config/area_registry/create":
			return wsReply{Result: map[string]any{"area_id": "living-room", "name": cmd["name"], "aliases": []string{}, "labels": []string{}}}
		case "config/area_registry/update":
			return wsReply{Result: map[string]any{"area_id": "living-room", "name": cmd["name"], "aliases": []string{}, "labels": []string{}, "floor_id": nil, "icon": nil}}
		case "config/area_registry/delete":
			if deleteFails {
				deleteFails = false
				areas = nil
				return wsReply{ErrCode: "invalid_info", ErrMsg: "Area ID doesn't exist"}
			}
			return wsReply{Result: "success"}
		case "config_entries/disable", "config_entries/update":
			return wsReply{Result: map[string]any{"require_restart": false}}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	ctx := context.Background()

	exposed, err := c.ListExposedEntities(ctx)
	if err != nil || !exposed["light.kitchen"]["conversation"] {
		t.Fatalf("ListExposedEntities() = %v, %v", exposed, err)
	}
	if err := c.ExposeEntity(ctx, []string{"conversation", "cloud.alexa"}, []string{"light.kitchen"}, true); err != nil {
		t.Fatalf("ExposeEntity() error: %v", err)
	}
	exposeCmd := cmds[len(cmds)-1]
	if exposeCmd["should_expose"] != true || len(exposeCmd["entity_ids"].([]any)) != 1 {
		t.Errorf("expose params = %v", exposeCmd)
	}

	floor := "living-room"
	icon := "mdi:sofa"
	created, err := c.CreateArea(ctx, AreaFields{Name: "Living Room", FloorID: &floor, Icon: &icon, Labels: []string{"l1"}})
	if err != nil || created.AreaID != "living-room" {
		t.Fatalf("CreateArea() = %+v, %v", created, err)
	}
	createAreaCmd := cmds[len(cmds)-1]
	if _, has := createAreaCmd["picture"]; !has {
		t.Errorf("create area should send nullable fields")
	}
	updated, err := c.UpdateArea(ctx, "living-room", AreaFields{Name: "Lounge"})
	if err != nil || updated.Name != "Lounge" {
		t.Fatalf("UpdateArea() = %+v, %v", updated, err)
	}
	updateAreaCmd := cmds[len(cmds)-1]
	if v, has := updateAreaCmd["floor_id"]; !has || v != nil {
		t.Errorf("update area floor_id = %v (present=%v), want explicit null", v, has)
	}
	if err := c.DeleteArea(ctx, "kitchen"); err != nil {
		t.Errorf("DeleteArea() error = %v, want nil when already gone", err)
	}

	if err := c.SetConfigEntryDisabled(ctx, "entry-1", true); err != nil {
		t.Fatalf("SetConfigEntryDisabled(true) error: %v", err)
	}
	if cmds[len(cmds)-1]["disabled_by"] != "user" {
		t.Errorf("disable params = %v", cmds[len(cmds)-1])
	}
	if err := c.SetConfigEntryDisabled(ctx, "entry-1", false); err != nil {
		t.Fatalf("SetConfigEntryDisabled(false) error: %v", err)
	}
	if v, has := cmds[len(cmds)-1]["disabled_by"]; !has || v != nil {
		t.Errorf("enable params = %v, want disabled_by null", cmds[len(cmds)-1])
	}
	if err := c.UpdateConfigEntryTitle(ctx, "entry-1", "New Title"); err != nil {
		t.Fatalf("UpdateConfigEntryTitle() error: %v", err)
	}
}
