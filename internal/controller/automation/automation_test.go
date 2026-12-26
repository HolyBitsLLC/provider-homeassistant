package automation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeConfigClient struct {
	items     map[string]json.RawMessage
	saves     []string
	saveBody  map[string]json.RawMessage
	deletes   []string
	getErr    error
	saveErr   error
	deleteErr error
}

func (f *fakeConfigClient) GetConfigItem(_ context.Context, component, key string) (json.RawMessage, bool, error) {
	if component != ha.ConfigComponentAutomation {
		return nil, false, errors.New("unexpected component " + component)
	}
	if f.getErr != nil {
		return nil, false, f.getErr
	}
	raw, ok := f.items[key]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), raw...), true, nil
}

func (f *fakeConfigClient) SaveConfigItem(_ context.Context, component, key string, config json.RawMessage) error {
	if component != ha.ConfigComponentAutomation {
		return errors.New("unexpected component " + component)
	}
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.items == nil {
		f.items = map[string]json.RawMessage{}
	}
	if f.saveBody == nil {
		f.saveBody = map[string]json.RawMessage{}
	}
	cp := append([]byte(nil), config...)
	f.items[key] = cp
	f.saveBody[key] = cp
	f.saves = append(f.saves, key)
	return nil
}

func (f *fakeConfigClient) DeleteConfigItem(_ context.Context, component, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.items, key)
	f.deletes = append(f.deletes, key)
	return nil
}

func rawConfig(s string) apiextensionsv1.JSON { return apiextensionsv1.JSON{Raw: []byte(s)} }

func newCR(configID, config string) *v1alpha1.Automation {
	return &v1alpha1.Automation{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "crossplane-system"},
		Spec: v1alpha1.AutomationSpec{ForProvider: v1alpha1.AutomationParameters{
			ConfigID: configID,
			Config:   rawConfig(config),
		}},
	}
}

func TestAutomationLifecycleAndHAKeyRewrite(t *testing.T) {
	ctx := context.Background()
	fake := &fakeConfigClient{items: map[string]json.RawMessage{}}
	ext := &external{client: fake}
	cr := newCR("moon", `{"alias":"Moon","trigger":[{"trigger":"state"}],"action":[{"service":"light.turn_on","target":{"entity_id":"light.kitchen"}}]}`)

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "moon" {
		t.Errorf("external-name = %q, want moon", meta.GetExternalName(cr))
	}
	var sent map[string]any
	if err := json.Unmarshal(fake.saveBody["moon"], &sent); err != nil {
		t.Fatalf("decode posted config: %v", err)
	}
	if sent["id"] != "moon" {
		t.Errorf("posted config id = %v, want moon", sent["id"])
	}
	if cr.Status.AtProvider.ConfigID != "moon" || cr.Status.AtProvider.Alias != "Moon" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	// Simulate Home Assistant's in-place validation rewrite: trigger->triggers,
	// action->actions, nested service->action, plus key reordering.
	fake.items["moon"] = json.RawMessage(`{"actions":[{"target":{"entity_id":"light.kitchen"},"action":"light.turn_on"}],"alias":"Moon","id":"moon","triggers":[{"trigger":"state"}]}`)
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(HA rewritten) = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Real drift: changed alias/actions.
	cr.Spec.ForProvider.Config = rawConfig(`{"alias":"Moon Two","triggers":[],"actions":[]}`)
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.saves) != 2 || fake.saves[1] != "moon" {
		t.Errorf("saves = %v", fake.saves)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v", obs, err)
	}
	if cr.Status.AtProvider.Alias != "Moon Two" {
		t.Errorf("status alias = %q", cr.Status.AtProvider.Alias)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fake.deletes) != 1 || fake.deletes[0] != "moon" {
		t.Errorf("deletes = %v", fake.deletes)
	}
	if _, found := fake.items["moon"]; found {
		t.Errorf("item still exists after delete")
	}
}

func TestAutomationAdoptionValidationAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeConfigClient{items: map[string]json.RawMessage{
		"sun": json.RawMessage(`{"id":"sun","alias":"Sun","triggers":[],"actions":[]}`),
	}}
	ext := &external{client: fake}

	adopt := &v1alpha1.Automation{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopt", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "sun"},
		},
		Spec: v1alpha1.AutomationSpec{ForProvider: v1alpha1.AutomationParameters{
			ConfigID: "sun", Config: rawConfig(`{"alias":"Sun","triggers":[],"actions":[]}`),
		}},
	}
	obs, err := ext.Observe(ctx, adopt)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists+uptodate", obs, err)
	}
	adopt.Annotations["crossplane.io/external-name"] = "other"
	if _, err := ext.Observe(ctx, adopt); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("Observe(mismatched external-name) error = %v, want immutable error", err)
	}
	if _, err := ext.Update(ctx, adopt); err == nil {
		t.Fatalf("Update(mismatched external-name) error = nil")
	}

	// Config id conflict and non-object config.
	bad := newCR("moon", `{"id":"sun"}`)
	if _, err := ext.Observe(ctx, bad); err == nil || !strings.Contains(err.Error(), "config.id") {
		t.Fatalf("Observe(conflicting id) error = %v", err)
	}
	bad = newCR("moon", `["not","object"]`)
	if _, err := ext.Observe(ctx, bad); err == nil {
		t.Fatalf("Observe(array config) error = nil")
	}
	noID := &v1alpha1.Automation{ObjectMeta: metav1.ObjectMeta{Name: "x"}}
	if _, err := ext.Observe(ctx, noID); err == nil {
		t.Fatalf("Observe(no configId) error = nil")
	}

	// HA validation error on save is wrapped and external-name is not set.
	fake.saveErr = errors.New("Message malformed: invalid automation")
	fresh := newCR("bad", `{"alias":"Bad","triggers":[],"actions":[]}`)
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "invalid automation") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.saveErr = nil
	fake.getErr = errors.New("boom")
	if _, err := ext.Observe(ctx, adopt); err == nil {
		t.Fatalf("Observe(error) = nil")
	}
	noExt := &v1alpha1.Automation{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noExt); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
	// Missing in HA returns ResourceExists false.
	fake.getErr = nil
	adopt.Annotations["crossplane.io/external-name"] = "sun"
	fake.items = map[string]json.RawMessage{}
	if obs, err := ext.Observe(ctx, adopt); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(deleted in HA) = %+v, %v; want not exists", obs, err)
	}
}
