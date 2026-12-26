package devicelabel

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

func cloneDevice(d *ha.DeviceEntry) *ha.DeviceEntry {
	if d == nil {
		return nil
	}
	cp := *d
	cp.Labels = append([]string(nil), d.Labels...)
	return &cp
}

type fakeDeviceClient struct {
	devices          map[string]*ha.DeviceEntry
	updates          []ha.DeviceUpdate
	getErr           error
	updateErr        error
	dropMissingLabel bool
}

func (f *fakeDeviceClient) GetDevice(_ context.Context, deviceID string) (*ha.DeviceEntry, bool, error) {
	if f.getErr != nil {
		return nil, false, f.getErr
	}
	d, ok := f.devices[deviceID]
	if !ok {
		return nil, false, nil
	}
	return cloneDevice(d), true, nil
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
	if update.Labels != nil {
		labels := append([]string(nil), (*update.Labels)...)
		if f.dropMissingLabel {
			labels = slices.DeleteFunc(labels, func(l string) bool { return l == "missing-label" })
		}
		d.Labels = labels
	}
	return cloneDevice(d), nil
}

func TestDeviceLabelLifecyclePreservesOtherLabels(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDeviceClient{devices: map[string]*ha.DeviceEntry{
		"dev-1": {ID: "dev-1", Name: "Hall Sensor", Labels: []string{"l-existing", "l-other"}},
	}}
	ext := &external{client: fake}
	cr := &v1alpha1.DeviceLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "hall-new", Namespace: "crossplane-system"},
		Spec: v1alpha1.DeviceLabelSpec{ForProvider: v1alpha1.DeviceLabelParameters{
			DeviceID: "dev-1", LabelID: "l-new",
		}},
	}

	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "dev-1/l-new" {
		t.Errorf("external-name = %q", meta.GetExternalName(cr))
	}
	if got := strings.Join(fake.devices["dev-1"].Labels, ","); got != "l-existing,l-other,l-new" {
		t.Errorf("labels after create = %q, want l-existing,l-other,l-new", got)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists+up-to-date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready not Available")
	}
	if cr.Status.AtProvider.DeviceID != "dev-1" || cr.Status.AtProvider.LabelID != "l-new" || len(cr.Status.AtProvider.Labels) != 3 {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create(idempotent) error: %v", err)
	}
	if len(fake.updates) != 1 {
		t.Errorf("idempotent create issued extra update: %d", len(fake.updates))
	}

	// Drift: label removed externally while another label is added.
	fake.devices["dev-1"].Labels = []string{"l-existing", "l-concurrent"}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if got := strings.Join(fake.devices["dev-1"].Labels, ","); got != "l-existing,l-concurrent,l-new" {
		t.Errorf("labels after update = %q", got)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if got := strings.Join(fake.devices["dev-1"].Labels, ","); got != "l-existing,l-concurrent" {
		t.Errorf("labels after delete = %q, want l-existing,l-concurrent", got)
	}
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(absent label) error: %v", err)
	}
	fake.devices = map[string]*ha.DeviceEntry{}
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(absent device) error: %v", err)
	}
}

func TestDeviceLabelAdoptionErrorsAndMissingLabel(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDeviceClient{devices: map[string]*ha.DeviceEntry{
		"dev-1": {ID: "dev-1", Labels: []string{"l1"}},
	}}
	ext := &external{client: fake}

	adopt := &v1alpha1.DeviceLabel{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopt", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "dev-1/l1"},
		},
		Spec: v1alpha1.DeviceLabelSpec{ForProvider: v1alpha1.DeviceLabelParameters{DeviceID: "dev-1", LabelID: "l1"}},
	}
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists+up-to-date", obs, err)
	}
	fake.devices["dev-1"].Labels = nil
	if _, err := ext.Update(ctx, adopt); err != nil {
		t.Fatalf("Update(adopt) error: %v", err)
	}
	if got := strings.Join(fake.devices["dev-1"].Labels, ","); got != "l1" {
		t.Errorf("labels = %q, want l1", got)
	}
	adopt.Annotations["crossplane.io/external-name"] = "dev-1/other"
	if _, err := ext.Observe(ctx, adopt); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("Observe(mismatch) error = %v", err)
	}
	adopt.Annotations["crossplane.io/external-name"] = "bad"
	if _, err := ext.Observe(ctx, adopt); err == nil {
		t.Fatalf("Observe(malformed) error = nil")
	}

	missing := &v1alpha1.DeviceLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "missing", Namespace: "crossplane-system"},
		Spec:       v1alpha1.DeviceLabelSpec{ForProvider: v1alpha1.DeviceLabelParameters{DeviceID: "dev-missing", LabelID: "l1"}},
	}
	if _, err := ext.Create(ctx, missing); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("Create(missing device) error = %v", err)
	}
	if meta.GetExternalName(missing) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(missing))
	}

	fake.dropMissingLabel = true
	badLabel := &v1alpha1.DeviceLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "bad", Namespace: "crossplane-system"},
		Spec:       v1alpha1.DeviceLabelSpec{ForProvider: v1alpha1.DeviceLabelParameters{DeviceID: "dev-1", LabelID: "missing-label"}},
	}
	if _, err := ext.Create(ctx, badLabel); err == nil || !strings.Contains(err.Error(), "did not retain") {
		t.Fatalf("Create(unknown label) error = %v", err)
	}
	if _, err := ext.Observe(ctx, &v1alpha1.DeviceLabel{ObjectMeta: metav1.ObjectMeta{Name: "x"}}); err == nil {
		t.Fatalf("Observe(empty spec) error = nil")
	}
	fake.getErr = errors.New("boom")
	if _, err := ext.Observe(ctx, adopt); err == nil {
		t.Fatalf("Observe(error) = nil")
	}
	fake.getErr = nil
	if _, err := ext.Update(ctx, &v1alpha1.DeviceLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "x"},
		Spec:       v1alpha1.DeviceLabelSpec{ForProvider: v1alpha1.DeviceLabelParameters{DeviceID: "dev-1", LabelID: "l1"}},
	}); err == nil {
		t.Fatalf("Update(no external-name) error = nil")
	}
	noExt := &v1alpha1.DeviceLabel{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noExt); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}

func TestParseExternalName(t *testing.T) {
	if got := ExternalName("dev-1", "l1"); got != "dev-1/l1" {
		t.Errorf("ExternalName = %q", got)
	}
	d, l, err := ParseExternalName("dev-1/l1")
	if err != nil || d != "dev-1" || l != "l1" {
		t.Errorf("ParseExternalName = %q, %q, %v", d, l, err)
	}
	for _, bad := range []string{"", "a", "/l1", "a/", "a/b/c"} {
		if _, _, err := ParseExternalName(bad); err == nil {
			t.Errorf("ParseExternalName(%q) error = nil, want error", bad)
		}
	}
}
