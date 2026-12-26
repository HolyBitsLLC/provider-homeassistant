package entitysettings

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeEntityClient struct {
	entries    map[string]*ha.EntityRegistryEntry
	updates    []ha.EntityRegistryUpdate
	getErr     error
	updateErr  error
	updateCall int
}

func cloneEntityEntry(e *ha.EntityRegistryEntry) *ha.EntityRegistryEntry {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Name = copyPtr(e.Name)
	cp.Icon = copyPtr(e.Icon)
	cp.AreaID = copyPtr(e.AreaID)
	cp.HiddenBy = copyPtr(e.HiddenBy)
	cp.DisabledBy = copyPtr(e.DisabledBy)
	cp.Labels = append([]string(nil), e.Labels...)
	cp.Aliases = nil
	for _, a := range e.Aliases {
		cp.Aliases = append(cp.Aliases, copyPtr(a))
	}
	return &cp
}

func copyPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (f *fakeEntityClient) GetEntityRegistryEntry(_ context.Context, entityID string) (*ha.EntityRegistryEntry, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	entry, ok := f.entries[entityID]
	if !ok {
		return nil, ha.ErrNotFound
	}
	return cloneEntityEntry(entry), nil
}

func (f *fakeEntityClient) UpdateEntityRegistryEntry(_ context.Context, entityID string, update ha.EntityRegistryUpdate) (*ha.EntityRegistryEntry, error) {
	f.updateCall++
	f.updates = append(f.updates, update)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	entry, ok := f.entries[entityID]
	if !ok {
		return nil, ha.ErrNotFound
	}
	applied := cloneEntityEntry(entry)
	if update.Name != nil {
		applied.Name = copyPtr(update.Name.Value)
	}
	if update.Icon != nil {
		applied.Icon = copyPtr(update.Icon.Value)
	}
	if update.AreaID != nil {
		applied.AreaID = copyPtr(update.AreaID.Value)
	}
	if update.Labels != nil {
		applied.Labels = append([]string(nil), (*update.Labels)...)
	}
	if update.Aliases != nil {
		applied.Aliases = nil
		for _, a := range *update.Aliases {
			v := a
			applied.Aliases = append(applied.Aliases, &v)
		}
	}
	if update.Hidden != nil {
		if *update.Hidden {
			applied.HiddenBy = strPtr("user")
		} else {
			applied.HiddenBy = nil
		}
	}
	if update.Disabled != nil {
		if *update.Disabled {
			applied.DisabledBy = strPtr("user")
		} else {
			applied.DisabledBy = nil
		}
	}
	f.entries[entityID] = applied
	return cloneEntityEntry(applied), nil
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func sampleEntry() *ha.EntityRegistryEntry {
	return &ha.EntityRegistryEntry{
		EntityID: "light.kitchen", ID: "ent-1", Platform: "hue", OriginalName: "Kitchen Light",
		Name: strPtr("Old Name"), Icon: strPtr("mdi:old"), AreaID: strPtr("old-area"),
		Labels: []string{"a", "b"}, HiddenBy: nil, DisabledBy: nil,
		Aliases: []*string{strPtr("old-alias"), nil},
	}
}

func TestEntitySettingsAdoptCreateUpdateAndNoopDelete(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEntityClient{entries: map[string]*ha.EntityRegistryEntry{"light.kitchen": sampleEntry()}}
	ext := &external{client: fake}
	cr := &v1alpha1.EntitySettings{
		ObjectMeta: metav1.ObjectMeta{Name: "kitchen-settings", Namespace: "crossplane-system"},
		Spec: v1alpha1.EntitySettingsSpec{ForProvider: v1alpha1.EntitySettingsParameters{
			EntityID: "light.kitchen",
			Name:     strPtr("Counter Light"),
			Icon:     strPtr(""), // empty string clears the override
			Labels:   []string{"b", "c"},
			Aliases:  []string{"counter", "main"},
			Hidden:   boolPtr(true),
			Disabled: boolPtr(true),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "light.kitchen" {
		t.Errorf("external-name = %q, want light.kitchen", meta.GetExternalName(cr))
	}
	if cr.Status.AtProvider.RegistryID != "ent-1" || cr.Status.AtProvider.Platform != "hue" || cr.Status.AtProvider.OriginalName != "Kitchen Light" {
		t.Errorf("status observation = %+v", cr.Status.AtProvider)
	}
	// Create only adopts; overrides are applied by Update on the next reconcile.
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(after adopt) = %+v, %v; want exists and drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updates) != 1 {
		t.Fatalf("update calls = %d, want 1", len(fake.updates))
	}
	upd := fake.updates[0]
	if upd.Name == nil || upd.Name.Value == nil || *upd.Name.Value != "Counter Light" {
		t.Errorf("update name = %+v", upd.Name)
	}
	if upd.Icon == nil || upd.Icon.Value != nil {
		t.Errorf("update icon = %+v, want explicit null", upd.Icon)
	}
	if upd.AreaID != nil {
		t.Errorf("update sent unmanaged areaId: %+v", upd.AreaID)
	}
	if upd.Labels == nil || !ha.StringSetEqual(*upd.Labels, []string{"b", "c"}) {
		t.Errorf("update labels = %+v", upd.Labels)
	}
	if upd.Aliases == nil || !ha.StringSetEqual(*upd.Aliases, []string{"counter", "main"}) {
		t.Errorf("update aliases = %+v", upd.Aliases)
	}
	if upd.Hidden == nil || !*upd.Hidden || upd.Disabled == nil || !*upd.Disabled {
		t.Errorf("update hidden/disabled = %+v / %+v", upd.Hidden, upd.Disabled)
	}
	if cr.Status.AtProvider.Name == nil || *cr.Status.AtProvider.Name != "Counter Light" || cr.Status.AtProvider.Hidden == nil || !*cr.Status.AtProvider.Hidden {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	// areaId was unmanaged and stays unchanged.
	if fake.entries["light.kitchen"].AreaID == nil || *fake.entries["light.kitchen"].AreaID != "old-area" {
		t.Errorf("unmanaged areaId was modified: %+v", fake.entries["light.kitchen"].AreaID)
	}

	// Orders of labels/aliases do not matter.
	fake.entries["light.kitchen"].Labels = []string{"c", "b"}
	fake.entries["light.kitchen"].Aliases = []*string{strPtr("main"), strPtr("counter")}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	// Delete is a no-op: entity and overrides remain.
	updatesBefore := len(fake.updates)
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fake.updates) != updatesBefore {
		t.Errorf("Delete called Update")
	}
	if fake.entries["light.kitchen"] == nil {
		t.Errorf("Delete removed entity")
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists {
		t.Fatalf("Observe(after delete no-op) = %+v, %v; want exists", obs, err)
	}
}

func TestEntitySettingsOmittedFieldsUnmanagedAndAdoption(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEntityClient{entries: map[string]*ha.EntityRegistryEntry{"light.kitchen": sampleEntry()}}
	ext := &external{client: fake}
	cr := &v1alpha1.EntitySettings{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopted", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "light.kitchen"},
		},
		Spec: v1alpha1.EntitySettingsSpec{ForProvider: v1alpha1.EntitySettingsParameters{EntityID: "light.kitchen"}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(no managed fields) = %+v, %v; want up to date", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(no managed fields) error: %v", err)
	}
	if fake.updateCall != 0 {
		t.Errorf("Update called HA with no managed fields")
	}

	// Hidden/disabled false clear existing user overrides.
	cr.Spec.ForProvider.Hidden = boolPtr(false)
	cr.Spec.ForProvider.Disabled = boolPtr(false)
	cr.Spec.ForProvider.Aliases = []string{}
	cr.Spec.ForProvider.Labels = []string{}
	fake.entries["light.kitchen"].HiddenBy = strPtr("user")
	fake.entries["light.kitchen"].DisabledBy = strPtr("user")
	fake.entries["light.kitchen"].Name = nil
	fake.entries["light.kitchen"].Icon = nil
	fake.entries["light.kitchen"].AreaID = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(field clears) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(field clears) error: %v", err)
	}
	upd := fake.updates[len(fake.updates)-1]
	if upd.Name != nil || upd.Icon != nil || upd.AreaID != nil {
		t.Errorf("update sent unmanaged string fields: %+v", upd)
	}
	if upd.Hidden == nil || *upd.Hidden || upd.Disabled == nil || *upd.Disabled {
		t.Errorf("update hidden/disabled = %+v/%+v, want false", upd.Hidden, upd.Disabled)
	}
	if upd.Aliases == nil || len(*upd.Aliases) != 0 || upd.Labels == nil || len(*upd.Labels) != 0 {
		t.Errorf("update aliases/labels = %+v / %+v, want empty lists", upd.Aliases, upd.Labels)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(cleared) = %+v, %v; want up to date", obs, err)
	}
}

func TestEntitySettingsErrorsAndImmutableExternalName(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEntityClient{entries: map[string]*ha.EntityRegistryEntry{}}
	ext := &external{client: fake}
	missing := &v1alpha1.EntitySettings{
		ObjectMeta: metav1.ObjectMeta{Name: "missing", Namespace: "crossplane-system"},
		Spec:       v1alpha1.EntitySettingsSpec{ForProvider: v1alpha1.EntitySettingsParameters{EntityID: "light.missing"}},
	}
	if _, err := ext.Create(ctx, missing); err == nil || !strings.Contains(err.Error(), "cannot create entities") {
		t.Fatalf("Create(missing entity) error = %v, want clear not-exists error", err)
	}
	meta.SetExternalName(missing, "light.missing")
	if _, err := ext.Observe(ctx, missing); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("Observe(missing entity) error = %v, want clear not-exists error", err)
	}

	mismatch := &v1alpha1.EntitySettings{
		ObjectMeta: metav1.ObjectMeta{
			Name: "mismatch", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "light.other"},
		},
		Spec: v1alpha1.EntitySettingsSpec{ForProvider: v1alpha1.EntitySettingsParameters{EntityID: "light.kitchen"}},
	}
	if _, err := ext.Observe(ctx, mismatch); err == nil || !strings.Contains(err.Error(), "must equal") {
		t.Fatalf("Observe(external-name mismatch) error = %v, want immutable error", err)
	}

	fake.entries["light.kitchen"] = sampleEntry()
	fake.updateErr = errors.New("boom")
	cr := &v1alpha1.EntitySettings{
		ObjectMeta: metav1.ObjectMeta{
			Name: "err", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "light.kitchen"},
		},
		Spec: v1alpha1.EntitySettingsSpec{ForProvider: v1alpha1.EntitySettingsParameters{
			EntityID: "light.kitchen", Name: strPtr("New"),
		}},
	}
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update") {
		t.Fatalf("Update(error) error = %v", err)
	}

	// Unknown resource type check.
	if _, err := ext.Observe(ctx, &v1alpha1.Area{}); err == nil || !strings.Contains(err.Error(), errNotEntitySettings) {
		t.Errorf("Observe(wrong type) error = %v", err)
	}
}
