package devicesettings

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

type fakeDeviceClient struct {
	devices   map[string]*ha.DeviceEntry
	updates   []ha.DeviceUpdate
	listErr   error
	updateErr error
}

func copyStr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneDevice(d *ha.DeviceEntry) *ha.DeviceEntry {
	if d == nil {
		return nil
	}
	cp := *d
	cp.NameByUser = copyStr(d.NameByUser)
	cp.AreaID = copyStr(d.AreaID)
	cp.DisabledBy = copyStr(d.DisabledBy)
	cp.Labels = append([]string(nil), d.Labels...)
	return &cp
}

func (f *fakeDeviceClient) ListDevices(_ context.Context) ([]ha.DeviceEntry, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]ha.DeviceEntry, 0, len(f.devices))
	for _, d := range f.devices {
		out = append(out, *cloneDevice(d))
	}
	return out, nil
}

func (f *fakeDeviceClient) UpdateDevice(_ context.Context, deviceID string, update ha.DeviceUpdate) (*ha.DeviceEntry, error) {
	f.updates = append(f.updates, update)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	d, ok := f.devices[deviceID]
	if !ok {
		return nil, ha.ErrNotFound
	}
	applied := cloneDevice(d)
	if update.NameByUser != nil {
		applied.NameByUser = copyStr(update.NameByUser.Value)
	}
	if update.AreaID != nil {
		applied.AreaID = copyStr(update.AreaID.Value)
	}
	if update.Labels != nil {
		applied.Labels = append([]string(nil), (*update.Labels)...)
	}
	if update.Disabled != nil {
		if *update.Disabled {
			applied.DisabledBy = strPtr("user")
		} else {
			applied.DisabledBy = nil
		}
	}
	f.devices[deviceID] = applied
	return cloneDevice(applied), nil
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestDeviceSettingsLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDeviceClient{devices: map[string]*ha.DeviceEntry{
		"dev-1": {
			ID: "dev-1", Name: "Hall Sensor", NameByUser: strPtr("Old"), AreaID: strPtr("hall"),
			Labels: []string{"a"}, DisabledBy: nil,
		},
	}}
	ext := &external{client: fake}
	cr := &v1alpha1.DeviceSettings{
		ObjectMeta: metav1.ObjectMeta{Name: "hall", Namespace: "crossplane-system"},
		Spec: v1alpha1.DeviceSettingsSpec{ForProvider: v1alpha1.DeviceSettingsParameters{
			DeviceID: "dev-1", NameByUser: strPtr("Hallway Sensor"), Labels: []string{"b"}, Disabled: boolPtr(true),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "dev-1" {
		t.Errorf("external-name = %q, want dev-1", meta.GetExternalName(cr))
	}
	if cr.Status.AtProvider.DeviceID != "dev-1" || cr.Status.AtProvider.Name != "Hall Sensor" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(after adopt) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	upd := fake.updates[0]
	if upd.NameByUser == nil || upd.NameByUser.Value == nil || *upd.NameByUser.Value != "Hallway Sensor" {
		t.Errorf("update nameByUser = %+v", upd.NameByUser)
	}
	if upd.AreaID != nil {
		t.Errorf("update sent unmanaged areaId")
	}
	if upd.Labels == nil || len(*upd.Labels) != 1 || (*upd.Labels)[0] != "b" {
		t.Errorf("update labels = %+v", upd.Labels)
	}
	if upd.Disabled == nil || !*upd.Disabled {
		t.Errorf("update disabled = %+v", upd.Disabled)
	}
	if fake.devices["dev-1"].AreaID == nil || *fake.devices["dev-1"].AreaID != "hall" {
		t.Errorf("unmanaged areaId changed")
	}
	// Labels are compared as a set.
	fake.devices["dev-1"].Labels = []string{"b"}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}
	if cr.Status.AtProvider.Disabled == nil || !*cr.Status.AtProvider.Disabled {
		t.Errorf("status disabled = %+v", cr.Status.AtProvider.Disabled)
	}

	// Clearing name and labels.
	cr.Spec.ForProvider.NameByUser = strPtr("")
	cr.Spec.ForProvider.Labels = []string{}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(clears) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(clears) error: %v", err)
	}
	clearUpd := fake.updates[len(fake.updates)-1]
	if clearUpd.NameByUser == nil || clearUpd.NameByUser.Value != nil {
		t.Errorf("clear nameByUser = %+v, want explicit null", clearUpd.NameByUser)
	}
	if clearUpd.AreaID != nil {
		t.Errorf("update sent unmanaged areaId: %+v", clearUpd.AreaID)
	}
	if clearUpd.Disabled == nil || !*clearUpd.Disabled {
		t.Errorf("update dropped managed disabled field: %+v", clearUpd.Disabled)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after clears) = %+v, %v; want up to date", obs, err)
	}

	// Delete no-op.
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if fake.devices["dev-1"] == nil {
		t.Errorf("Delete removed device")
	}
}

func TestDeviceSettingsAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDeviceClient{devices: map[string]*ha.DeviceEntry{
		"dev-1": {ID: "dev-1", Name: "Sensor", AreaID: strPtr("hall"), Labels: []string{"l"}},
	}}
	ext := &external{client: fake}
	cr := &v1alpha1.DeviceSettings{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopt", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "dev-1"},
		},
		Spec: v1alpha1.DeviceSettingsSpec{ForProvider: v1alpha1.DeviceSettingsParameters{DeviceID: "dev-1"}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt no fields) = %+v, %v; want up to date", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(no fields) error: %v", err)
	}
	if len(fake.updates) != 0 {
		t.Errorf("Update called HA with no managed fields")
	}

	cr.Spec.ForProvider.DeviceID = "dev-2"
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "must equal") {
		t.Fatalf("Observe(mismatch) error = %v, want immutable error", err)
	}
	cr.Spec.ForProvider.DeviceID = "dev-1"

	missing := &v1alpha1.DeviceSettings{
		ObjectMeta: metav1.ObjectMeta{Name: "missing", Namespace: "crossplane-system"},
		Spec:       v1alpha1.DeviceSettingsSpec{ForProvider: v1alpha1.DeviceSettingsParameters{DeviceID: "dev-none"}},
	}
	if _, err := ext.Create(ctx, missing); err == nil || !strings.Contains(err.Error(), "cannot create devices") {
		t.Fatalf("Create(missing) error = %v", err)
	}
	meta.SetExternalName(missing, "dev-none")
	if _, err := ext.Observe(ctx, missing); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("Observe(missing) error = %v", err)
	}

	fake.listErr = errors.New("list boom")
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot observe") {
		t.Fatalf("Observe(list error) = %v", err)
	}
	fake.listErr = nil
	fake.updateErr = errors.New("update boom")
	cr.Spec.ForProvider.Disabled = boolPtr(true)
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update") {
		t.Fatalf("Update(error) = %v", err)
	}
}
