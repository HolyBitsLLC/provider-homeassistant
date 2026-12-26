package inputdatetime

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeClient struct {
	entries   []ha.InputDatetimeEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.InputDatetimeFields
	updated   []ha.InputDatetimeFields
	deleted   []string
}

func (f *fakeClient) ListInputDatetimes(_ context.Context) ([]ha.InputDatetimeEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateInputDatetime(_ context.Context, fields ha.InputDatetimeFields) (*ha.InputDatetimeEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.InputDatetimeEntry{
		ID: f.nextID, Name: fields.Name, HasDate: boolValue(fields.HasDate, false), HasTime: boolValue(fields.HasTime, false),
		Icon: fields.Icon, Initial: fields.Initial,
	}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateInputDatetime(_ context.Context, id string, fields ha.InputDatetimeFields) (*ha.InputDatetimeEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i].Name = fields.Name
		f.entries[i].HasDate = boolValue(fields.HasDate, false)
		f.entries[i].HasTime = boolValue(fields.HasTime, false)
		f.entries[i].Icon = fields.Icon
		f.entries[i].Initial = fields.Initial
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteInputDatetime(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }

func TestInputDatetimeLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "alarm"}
	ext := &external{client: fake}
	cr := &v1alpha1.InputDatetime{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.InputDatetimeSpec{ForProvider: v1alpha1.InputDatetimeParameters{
			Name: "Alarm", HasDate: boolPtr(true), HasTime: boolPtr(true),
			Icon: strPtr("mdi:calendar-clock"), Initial: strPtr("2026-12-25 07:00:00"),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "alarm" {
		t.Errorf("external-name = %q, want alarm", got)
	}
	if len(fake.created) != 1 || !boolValue(fake.created[0].HasDate, false) || !boolValue(fake.created[0].HasTime, false) {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "alarm" || !cr.Status.AtProvider.HasDate || !cr.Status.AtProvider.HasTime ||
		cr.Status.AtProvider.Initial == nil || *cr.Status.AtProvider.Initial != "2026-12-25 07:00:00" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: drop date, clear initial and icon.
	cr.Spec.ForProvider.HasDate = nil
	cr.Spec.ForProvider.Initial = nil
	cr.Spec.ForProvider.Icon = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].HasDate != nil || fake.updated[0].Initial != nil || fake.updated[0].Icon != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.HasDate || !cr.Status.AtProvider.HasTime || cr.Status.AtProvider.Initial != nil || cr.Status.AtProvider.Icon != nil {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"alarm"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestInputDatetimeAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.InputDatetimeEntry{{ID: "existing", Name: "Existing", HasDate: true, HasTime: false}}}
	ext := &external{client: fake}
	cr := &v1alpha1.InputDatetime{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec: v1alpha1.InputDatetimeSpec{ForProvider: v1alpha1.InputDatetimeParameters{
			Name: "Existing", HasDate: boolPtr(true),
		}},
	}
	// hasTime nil defaults to false and matches HA's stored false.
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "missing"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	invalid := &v1alpha1.InputDatetime{Spec: v1alpha1.InputDatetimeSpec{ForProvider: v1alpha1.InputDatetimeParameters{Name: "NoParts"}}}
	if _, err := ext.Create(ctx, invalid); err == nil || !strings.Contains(err.Error(), "hasDate") {
		t.Fatalf("Create(no parts) error = %v", err)
	}
	invalidFalse := &v1alpha1.InputDatetime{Spec: v1alpha1.InputDatetimeSpec{ForProvider: v1alpha1.InputDatetimeParameters{Name: "NoParts", HasDate: boolPtr(false), HasTime: boolPtr(false)}}}
	if _, err := ext.Create(ctx, invalidFalse); err == nil {
		t.Fatal("Create(false parts) error = nil, want validation error")
	}
	fake.createErr = errors.New("invalid_format: bad initial")
	fresh := &v1alpha1.InputDatetime{Spec: v1alpha1.InputDatetimeSpec{ForProvider: v1alpha1.InputDatetimeParameters{Name: "Dup", HasTime: boolPtr(true)}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "bad initial") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update input_datetime helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.InputDatetime{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
