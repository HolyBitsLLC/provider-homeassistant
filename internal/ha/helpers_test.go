package ha

import (
	"context"
	"strings"
	"testing"
	"time"
)

func boolPtr(v bool) *bool        { return &v }
func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }
func strPtrStr(v string) *string  { return &v }

func TestHelperStorageClientCRUD(t *testing.T) {
	ctx := context.Background()
	server, cmds := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		typ, _ := cmd["type"].(string)
		domain := strings.SplitN(typ, "/", 2)[0]
		op := strings.SplitN(typ, "/", 2)[1]
		switch domain + "/" + op {
		case "input_boolean/list":
			return wsReply{Result: []map[string]any{{"id": "flag", "name": "Flag", "initial": true, "icon": "mdi:toggle"}}}
		case "input_boolean/create", "input_boolean/update":
			return wsReply{Result: map[string]any{"id": "flag", "name": cmd["name"], "initial": cmd["initial"], "icon": cmd["icon"]}}
		case "input_button/list":
			return wsReply{Result: []map[string]any{{"id": "doorbell", "name": "Doorbell", "icon": nil}}}
		case "input_button/create", "input_button/update":
			return wsReply{Result: map[string]any{"id": "doorbell", "name": cmd["name"], "icon": cmd["icon"]}}
		case "input_datetime/list":
			return wsReply{Result: []map[string]any{{"id": "alarm", "name": "Alarm", "has_date": true, "has_time": true, "icon": "mdi:clock", "initial": "2026-12-25 07:00:00"}}}
		case "input_datetime/create", "input_datetime/update":
			return wsReply{Result: map[string]any{"id": "alarm", "name": cmd["name"], "has_date": true, "has_time": true, "icon": cmd["icon"], "initial": cmd["initial"]}}
		case "input_number/list":
			return wsReply{Result: []map[string]any{{"id": "target", "name": "Target", "min": 10, "max": 30, "initial": 20.5, "step": 0.5, "icon": "mdi:thermometer", "unit_of_measurement": "°C", "device_class": "temperature", "mode": "box"}}}
		case "input_number/create", "input_number/update":
			return wsReply{Result: map[string]any{"id": "target", "name": cmd["name"], "min": cmd["min"], "max": cmd["max"], "initial": cmd["initial"], "step": cmd["step"], "icon": cmd["icon"], "unit_of_measurement": cmd["unit_of_measurement"], "device_class": cmd["device_class"], "mode": cmd["mode"]}}
		case "input_select/list":
			return wsReply{Result: []map[string]any{{"id": "mode", "name": "Mode", "options": []string{"home", "away"}, "initial": "home", "icon": nil}}}
		case "input_select/create", "input_select/update":
			return wsReply{Result: map[string]any{"id": "mode", "name": cmd["name"], "options": cmd["options"], "initial": cmd["initial"], "icon": cmd["icon"]}}
		case "input_text/list":
			return wsReply{Result: []map[string]any{{"id": "pin", "name": "PIN", "min": 4, "max": 8, "initial": "1234", "icon": nil, "unit_of_measurement": nil, "pattern": "[0-9]+", "mode": "password"}}}
		case "input_text/create", "input_text/update":
			return wsReply{Result: map[string]any{"id": "pin", "name": cmd["name"], "min": cmd["min"], "max": cmd["max"], "initial": cmd["initial"], "pattern": cmd["pattern"], "mode": cmd["mode"]}}
		case "counter/list":
			return wsReply{Result: []map[string]any{{"id": "visits", "name": "Visits", "icon": "mdi:counter", "initial": 5, "maximum": 100, "minimum": 0, "restore": true, "step": 2}}}
		case "counter/create", "counter/update":
			return wsReply{Result: map[string]any{"id": "visits", "name": cmd["name"], "initial": cmd["initial"], "maximum": cmd["maximum"], "minimum": cmd["minimum"], "restore": cmd["restore"], "step": cmd["step"]}}
		case "timer/list":
			return wsReply{Result: []map[string]any{{"id": "tea", "name": "Tea", "icon": "mdi:timer", "duration": "0:05:00", "restore": true}}}
		case "timer/create", "timer/update":
			// Home Assistant normalizes durations to "H:MM:SS" on storage.
			return wsReply{Result: map[string]any{"id": "tea", "name": cmd["name"], "icon": cmd["icon"], "duration": "0:05:00", "restore": cmd["restore"]}}
		case "schedule/list":
			return wsReply{Result: []map[string]any{{
				"id": "work", "name": "Work", "icon": "mdi:briefcase",
				"monday":  []map[string]any{{"from": "08:00:00", "to": "12:00:00", "data": map[string]any{"state": "focus", "level": 2}}},
				"tuesday": []map[string]any{}, "wednesday": []map[string]any{}, "thursday": []map[string]any{},
				"friday": []map[string]any{}, "saturday": []map[string]any{}, "sunday": []map[string]any{},
			}}}
		case "schedule/create", "schedule/update":
			return wsReply{Result: map[string]any{
				"id": "work", "name": cmd["name"], "icon": cmd["icon"],
				"monday": cmd["monday"], "tuesday": cmd["tuesday"], "wednesday": cmd["wednesday"], "thursday": cmd["thursday"],
				"friday": cmd["friday"], "saturday": cmd["saturday"], "sunday": cmd["sunday"],
			}}
		case "input_boolean/delete", "input_button/delete", "input_datetime/delete", "input_number/delete",
			"input_select/delete", "input_text/delete", "counter/delete", "timer/delete", "schedule/delete":
			if cmd[domain+"_id"] == "missing" {
				return wsReply{ErrCode: "not_found", ErrMsg: "Unable to find " + domain + "_id missing"}
			}
			return wsReply{Result: nil}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: typ}
		}
	})
	c := newTestClient(t, server, 3*time.Second)

	// input_boolean
	ib, err := c.CreateInputBoolean(ctx, InputBooleanFields{Name: "Flag", Initial: boolPtr(true), Icon: strPtrStr("mdi:toggle")})
	if err != nil || ib.ID != "flag" || ib.Initial == nil || !*ib.Initial || ib.Icon == nil || *ib.Icon != "mdi:toggle" {
		t.Fatalf("CreateInputBoolean() = %+v, %v", ib, err)
	}
	ibs, err := c.ListInputBooleans(ctx)
	if err != nil || len(ibs) != 1 || ibs[0].ID != "flag" {
		t.Fatalf("ListInputBooleans() = %+v, %v", ibs, err)
	}
	if _, err := c.UpdateInputBoolean(ctx, "flag", InputBooleanFields{Name: "Renamed"}); err != nil {
		t.Fatalf("UpdateInputBoolean() error: %v", err)
	}
	if err := c.DeleteInputBoolean(ctx, "flag"); err != nil {
		t.Fatalf("DeleteInputBoolean() error: %v", err)
	}
	if err := c.DeleteInputBoolean(ctx, "missing"); err != nil {
		t.Fatalf("DeleteInputBoolean(missing) error: %v", err)
	}

	// input_button
	btn, err := c.CreateInputButton(ctx, InputButtonFields{Name: "Doorbell"})
	if err != nil || btn.ID != "doorbell" {
		t.Fatalf("CreateInputButton() = %+v, %v", btn, err)
	}
	if _, err := c.UpdateInputButton(ctx, "doorbell", InputButtonFields{Name: "Bell", Icon: strPtrStr("mdi:bell")}); err != nil {
		t.Fatalf("UpdateInputButton() error: %v", err)
	}
	if bs, err := c.ListInputButtons(ctx); err != nil || len(bs) != 1 || bs[0].Name != "Doorbell" {
		t.Fatalf("ListInputButtons() = %+v, %v", bs, err)
	}
	if err := c.DeleteInputButton(ctx, "missing"); err != nil {
		t.Fatalf("DeleteInputButton(missing) error: %v", err)
	}

	// input_datetime
	dt, err := c.CreateInputDatetime(ctx, InputDatetimeFields{Name: "Alarm", HasDate: boolPtr(true), HasTime: boolPtr(true), Initial: strPtrStr("2026-12-25 07:00:00")})
	if err != nil || dt.ID != "alarm" || !dt.HasDate || !dt.HasTime || dt.Initial == nil || *dt.Initial != "2026-12-25 07:00:00" {
		t.Fatalf("CreateInputDatetime() = %+v, %v", dt, err)
	}
	if _, err := c.UpdateInputDatetime(ctx, "alarm", InputDatetimeFields{Name: "Alarm", HasTime: boolPtr(true)}); err != nil {
		t.Fatalf("UpdateInputDatetime() error: %v", err)
	}
	if ds, err := c.ListInputDatetimes(ctx); err != nil || len(ds) != 1 || ds[0].HasDate != true {
		t.Fatalf("ListInputDatetimes() = %+v, %v", ds, err)
	}
	if err := c.DeleteInputDatetime(ctx, "missing"); err != nil {
		t.Fatalf("DeleteInputDatetime(missing) error: %v", err)
	}

	// input_number
	num, err := c.CreateInputNumber(ctx, InputNumberFields{
		Name: "Target", Min: 10, Max: 30, Initial: floatPtr(20.5), Step: floatPtr(0.5),
		Icon: strPtrStr("mdi:thermometer"), UnitOfMeasurement: strPtrStr("°C"), DeviceClass: strPtrStr("temperature"), Mode: strPtrStr("box"),
	})
	if err != nil || num.ID != "target" || num.Min != 10 || num.Max != 30 || num.Step != 0.5 || num.Mode != "box" ||
		num.UnitOfMeasurement == nil || *num.UnitOfMeasurement != "°C" || num.DeviceClass == nil || *num.DeviceClass != "temperature" {
		t.Fatalf("CreateInputNumber() = %+v, %v", num, err)
	}
	if _, err := c.UpdateInputNumber(ctx, "target", InputNumberFields{Name: "Target", Min: 0, Max: 1}); err != nil {
		t.Fatalf("UpdateInputNumber() error: %v", err)
	}
	if ns, err := c.ListInputNumbers(ctx); err != nil || len(ns) != 1 || ns[0].Step != 0.5 || ns[0].Mode != "box" {
		t.Fatalf("ListInputNumbers() = %+v, %v", ns, err)
	}
	if err := c.DeleteInputNumber(ctx, "missing"); err != nil {
		t.Fatalf("DeleteInputNumber(missing) error: %v", err)
	}

	// input_select
	sel, err := c.CreateInputSelect(ctx, InputSelectFields{Name: "Mode", Options: []string{"home", "away"}, Initial: strPtrStr("home")})
	if err != nil || sel.ID != "mode" || len(sel.Options) != 2 || sel.Initial == nil || *sel.Initial != "home" {
		t.Fatalf("CreateInputSelect() = %+v, %v", sel, err)
	}
	if _, err := c.UpdateInputSelect(ctx, "mode", InputSelectFields{Name: "Mode", Options: []string{"home"}}); err != nil {
		t.Fatalf("UpdateInputSelect() error: %v", err)
	}
	if ss, err := c.ListInputSelects(ctx); err != nil || len(ss) != 1 || len(ss[0].Options) != 2 {
		t.Fatalf("ListInputSelects() = %+v, %v", ss, err)
	}
	if err := c.DeleteInputSelect(ctx, "missing"); err != nil {
		t.Fatalf("DeleteInputSelect(missing) error: %v", err)
	}

	// input_text
	txt, err := c.CreateInputText(ctx, InputTextFields{
		Name: "PIN", Min: intPtrHA(4), Max: int64Ptr(8), Initial: strPtrStr("1234"),
		Pattern: strPtrStr("[0-9]+"), Mode: strPtrStr("password"),
	})
	if err != nil || txt.ID != "pin" || txt.Min != 4 || txt.Max != 8 || txt.Initial != "1234" || txt.Mode != "password" || txt.Pattern == nil {
		t.Fatalf("CreateInputText() = %+v, %v", txt, err)
	}
	if _, err := c.UpdateInputText(ctx, "pin", InputTextFields{Name: "PIN", Min: intPtrHA(4), Max: int64Ptr(8), Mode: strPtrStr("password")}); err != nil {
		t.Fatalf("UpdateInputText() error: %v", err)
	}
	if ts, err := c.ListInputTexts(ctx); err != nil || len(ts) != 1 || ts[0].Initial != "1234" {
		t.Fatalf("ListInputTexts() = %+v, %v", ts, err)
	}
	if err := c.DeleteInputText(ctx, "missing"); err != nil {
		t.Fatalf("DeleteInputText(missing) error: %v", err)
	}

	// counter
	ctr, err := c.CreateCounter(ctx, CounterFields{
		Name: "Visits", Icon: strPtrStr("mdi:counter"), Initial: int64Ptr(5),
		Maximum: int64Ptr(100), Minimum: int64Ptr(0), Restore: boolPtr(true), Step: int64Ptr(2),
	})
	if err != nil || ctr.ID != "visits" || ctr.Initial != 5 || ctr.Maximum == nil || *ctr.Maximum != 100 || !ctr.Restore || ctr.Step != 2 {
		t.Fatalf("CreateCounter() = %+v, %v", ctr, err)
	}
	if _, err := c.UpdateCounter(ctx, "visits", CounterFields{Name: "Visits"}); err != nil {
		t.Fatalf("UpdateCounter() error: %v", err)
	}
	if cs, err := c.ListCounters(ctx); err != nil || len(cs) != 1 || cs[0].Minimum == nil || *cs[0].Minimum != 0 {
		t.Fatalf("ListCounters() = %+v, %v", cs, err)
	}
	if err := c.DeleteCounter(ctx, "missing"); err != nil {
		t.Fatalf("DeleteCounter(missing) error: %v", err)
	}

	// timer
	tmr, err := c.CreateTimer(ctx, TimerFields{Name: "Tea", Icon: strPtrStr("mdi:timer"), Duration: strPtrStr("00:05:00"), Restore: boolPtr(true)})
	if err != nil || tmr.ID != "tea" || tmr.Duration != "0:05:00" || !tmr.Restore {
		t.Fatalf("CreateTimer() = %+v, %v", tmr, err)
	}
	if _, err := c.UpdateTimer(ctx, "tea", TimerFields{Name: "Tea", Duration: strPtrStr("00:10:00")}); err != nil {
		t.Fatalf("UpdateTimer() error: %v", err)
	}
	if tms, err := c.ListTimers(ctx); err != nil || len(tms) != 1 || tms[0].Duration != "0:05:00" {
		t.Fatalf("ListTimers() = %+v, %v", tms, err)
	}
	if err := c.DeleteTimer(ctx, "missing"); err != nil {
		t.Fatalf("DeleteTimer(missing) error: %v", err)
	}

	// schedule
	sched, err := c.CreateSchedule(ctx, ScheduleFields{
		Name: "Work", Icon: strPtrStr("mdi:briefcase"),
		Monday: []ScheduleTimeRange{{From: "08:00:00", To: "12:00:00", Data: map[string]any{"state": "focus", "level": float64(2)}}},
	})
	if err != nil || sched.ID != "work" || len(sched.Monday) != 1 || sched.Monday[0].Data["state"] != "focus" {
		t.Fatalf("CreateSchedule() = %+v, %v", sched, err)
	}
	if _, err := c.UpdateSchedule(ctx, "work", ScheduleFields{Name: "Work", Tuesday: []ScheduleTimeRange{{From: "09:00:00", To: "24:00:00"}}}); err != nil {
		t.Fatalf("UpdateSchedule() error: %v", err)
	}
	if scs, err := c.ListSchedules(ctx); err != nil || len(scs) != 1 || len(scs[0].Monday) != 1 || scs[0].Monday[0].To != "12:00:00" {
		t.Fatalf("ListSchedules() = %+v, %v", scs, err)
	}
	if err := c.DeleteSchedule(ctx, "missing"); err != nil {
		t.Fatalf("DeleteSchedule(missing) error: %v", err)
	}

	// Assert wire protocol details.
	byType := map[string]map[string]any{}
	for _, cmd := range *cmds {
		byType[cmd["type"].(string)] = cmd
	}
	if byType["input_boolean/create"]["initial"] != true || byType["input_boolean/update"]["name"] != "Renamed" {
		t.Errorf("input_boolean commands = %v / %v", byType["input_boolean/create"], byType["input_boolean/update"])
	}
	if _, has := byType["input_boolean/update"]["icon"]; has {
		t.Errorf("input_boolean update sent unset icon: %v", byType["input_boolean/update"])
	}
	if byType["input_button/update"]["input_button_id"] != "doorbell" {
		t.Errorf("input_button update = %v", byType["input_button/update"])
	}
	if _, has := byType["input_button/create"]["icon"]; has {
		t.Errorf("input_button create sent unset icon: %v", byType["input_button/create"])
	}
	if byType["input_datetime/create"]["has_date"] != true || byType["input_datetime/create"]["has_time"] != true || byType["input_datetime/create"]["initial"] != "2026-12-25 07:00:00" {
		t.Errorf("input_datetime create = %v", byType["input_datetime/create"])
	}
	if byType["input_datetime/update"]["input_datetime_id"] != "alarm" {
		t.Errorf("input_datetime update = %v", byType["input_datetime/update"])
	}
	if _, has := byType["input_datetime/update"]["has_date"]; has {
		t.Errorf("input_datetime update sent nil has_date: %v", byType["input_datetime/update"])
	}
	inc := byType["input_number/create"]
	if inc["min"] != float64(10) || inc["max"] != float64(30) || inc["unit_of_measurement"] != "°C" || inc["device_class"] != "temperature" || inc["mode"] != "box" || inc["step"] != 0.5 {
		t.Errorf("input_number create = %v", inc)
	}
	if _, has := byType["input_number/update"]["step"]; has {
		t.Errorf("input_number update sent nil step: %v", byType["input_number/update"])
	}
	if byType["input_select/create"]["input_select_id"] != nil {
		t.Errorf("input_select create unexpectedly has input_select_id: %v", byType["input_select/create"])
	}
	if byType["input_select/update"]["input_select_id"] != "mode" {
		t.Errorf("input_select update = %v", byType["input_select/update"])
	}
	tc := byType["input_text/create"]
	if tc["initial"] != "1234" || tc["pattern"] != "[0-9]+" || tc["mode"] != "password" {
		t.Errorf("input_text create = %v", tc)
	}
	if _, has := byType["input_text/update"]["initial"]; has {
		t.Errorf("input_text update sent nil initial: %v", byType["input_text/update"])
	}
	cc := byType["counter/create"]
	if cc["maximum"] != float64(100) || cc["minimum"] != float64(0) || cc["restore"] != true || cc["step"] != float64(2) {
		t.Errorf("counter create = %v", cc)
	}
	cu := byType["counter/update"]
	if v, has := cu["maximum"]; !has || v != nil {
		t.Errorf("counter update maximum = %v (has=%v), want explicit null", v, has)
	}
	if _, has := cu["initial"]; has {
		t.Errorf("counter update sent nil initial: %v", cu)
	}
	if byType["timer/create"]["duration"] != "00:05:00" || byType["timer/update"]["timer_id"] != "tea" {
		t.Errorf("timer commands = %v / %v", byType["timer/create"], byType["timer/update"])
	}
	sc := byType["schedule/create"]
	for _, day := range []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"} {
		if _, ok := sc[day].([]any); !ok {
			t.Errorf("schedule create %s = %T, want array", day, sc[day])
		}
		if _, ok := byType["schedule/update"][day].([]any); !ok {
			t.Errorf("schedule update %s = %T, want array", day, byType["schedule/update"][day])
		}
	}
	if byType["schedule/update"]["schedule_id"] != "work" {
		t.Errorf("schedule update = %v", byType["schedule/update"])
	}
}

func TestInputTextErrorRedaction(t *testing.T) {
	ctx := context.Background()
	secret := "hunter2-secret"
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		return wsReply{ErrCode: "invalid_format", ErrMsg: "Invalid data for input_text: " + secret + " too short"}
	})
	c := newTestClient(t, server, 3*time.Second)
	if _, err := c.CreateInputText(ctx, InputTextFields{Name: "Secret", Initial: strPtrStr(secret)}); err == nil {
		t.Fatal("CreateInputText() error = nil, want error")
	} else if strings.Contains(err.Error(), secret) {
		t.Fatalf("CreateInputText() error leaked initial: %v", err)
	} else if !strings.Contains(err.Error(), "[redacted]") {
		t.Errorf("CreateInputText() error = %v, want redaction marker", err)
	}
	if _, err := c.UpdateInputText(ctx, "id", InputTextFields{Name: "Secret", Initial: strPtrStr(secret)}); err == nil {
		t.Fatal("UpdateInputText() error = nil, want error")
	} else if strings.Contains(err.Error(), secret) {
		t.Fatalf("UpdateInputText() error leaked initial: %v", err)
	}
}

func TestHelperDeleteFallback(t *testing.T) {
	ctx := context.Background()
	present := false
	server, _ := newCommandWSServer(t, func(cmd map[string]any) wsReply {
		switch cmd["type"] {
		case "input_button/delete":
			return wsReply{ErrCode: "invalid_info", ErrMsg: "Button ID doesn't exist"}
		case "input_button/list":
			if present {
				return wsReply{Result: []map[string]any{{"id": "doorbell", "name": "Doorbell"}}}
			}
			return wsReply{Result: []map[string]any{}}
		default:
			return wsReply{ErrCode: "unknown_command", ErrMsg: "unknown"}
		}
	})
	c := newTestClient(t, server, 3*time.Second)
	if err := c.DeleteInputButton(ctx, "doorbell"); err != nil {
		t.Fatalf("DeleteInputButton(absent) error: %v, want nil", err)
	}
	present = true
	if err := c.DeleteInputButton(ctx, "doorbell"); err == nil || !strings.Contains(err.Error(), "cannot delete input_button helper") {
		t.Fatalf("DeleteInputButton(present) error = %v, want delete error", err)
	}
}

func intPtrHA(v int) *int { return &v }
