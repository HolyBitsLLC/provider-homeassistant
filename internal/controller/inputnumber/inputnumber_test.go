package inputnumber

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
	entries   []ha.InputNumberEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.InputNumberFields
	updated   []ha.InputNumberFields
	deleted   []string
}

func (f *fakeClient) ListInputNumbers(_ context.Context) ([]ha.InputNumberEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateInputNumber(_ context.Context, fields ha.InputNumberFields) (*ha.InputNumberEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.InputNumberEntry{
		ID: f.nextID, Name: fields.Name, Min: fields.Min, Max: fields.Max, Initial: fields.Initial,
		Step: floatValue(fields.Step, 1), Icon: fields.Icon, UnitOfMeasurement: fields.UnitOfMeasurement,
		DeviceClass: fields.DeviceClass, Mode: strValue(fields.Mode, "slider"),
	}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateInputNumber(_ context.Context, id string, fields ha.InputNumberFields) (*ha.InputNumberEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i] = ha.InputNumberEntry{
			ID: id, Name: fields.Name, Min: fields.Min, Max: fields.Max, Initial: fields.Initial,
			Step: floatValue(fields.Step, 1), Icon: fields.Icon, UnitOfMeasurement: fields.UnitOfMeasurement,
			DeviceClass: fields.DeviceClass, Mode: strValue(fields.Mode, "slider"),
		}
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteInputNumber(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func floatPtr(v float64) *float64 { return &v }
func strPtr(v string) *string     { return &v }

func TestInputNumberLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "target"}
	ext := &external{client: fake}
	cr := &v1alpha1.InputNumber{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.InputNumberSpec{ForProvider: v1alpha1.InputNumberParameters{
			Name: "Target Temperature", Min: 10, Max: 30, Initial: floatPtr(20.5), Step: floatPtr(0.5),
			Icon: strPtr("mdi:thermometer"), UnitOfMeasurement: strPtr("°C"), DeviceClass: strPtr("temperature"), Mode: strPtr("box"),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "target" {
		t.Errorf("external-name = %q, want target", got)
	}
	if len(fake.created) != 1 || fake.created[0].Min != 10 || fake.created[0].Max != 30 {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "target" || cr.Status.AtProvider.Min != 10 || cr.Status.AtProvider.Max != 30 ||
		cr.Status.AtProvider.Step != 0.5 || cr.Status.AtProvider.Mode != "box" ||
		cr.Status.AtProvider.Initial == nil || *cr.Status.AtProvider.Initial != 20.5 ||
		cr.Status.AtProvider.UnitOfMeasurement == nil || *cr.Status.AtProvider.UnitOfMeasurement != "°C" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: change bounds, clear optional fields; defaults step=1/mode=slider should converge.
	cr.Spec.ForProvider.Min = 0
	cr.Spec.ForProvider.Max = 100
	cr.Spec.ForProvider.Initial = nil
	cr.Spec.ForProvider.Step = nil
	cr.Spec.ForProvider.Mode = nil
	cr.Spec.ForProvider.Icon = nil
	cr.Spec.ForProvider.UnitOfMeasurement = nil
	cr.Spec.ForProvider.DeviceClass = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Step != nil || fake.updated[0].Mode != nil || fake.updated[0].Initial != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Step != 1 || cr.Status.AtProvider.Mode != "slider" || cr.Status.AtProvider.Icon != nil {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"target"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestInputNumberAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.InputNumberEntry{{
		ID: "existing", Name: "Existing", Min: 0, Max: 10, Step: 1, Mode: "slider",
	}}}
	ext := &external{client: fake}
	cr := &v1alpha1.InputNumber{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec:       v1alpha1.InputNumberSpec{ForProvider: v1alpha1.InputNumberParameters{Name: "Existing", Min: 0, Max: 10}},
	}
	// nil step/mode default to 1/slider and match HA's stored defaults.
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "missing"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	badCases := []v1alpha1.InputNumberParameters{
		{Name: "Bad", Min: 10, Max: 10},
		{Name: "Bad", Min: 10, Max: 5},
		{Name: "Bad", Min: 0, Max: 10, Initial: floatPtr(11)},
		{Name: "Bad", Min: 0, Max: 10, Step: floatPtr(0)},
		{Name: "Bad", Min: 0, Max: 10, Mode: strPtr("dial")},
		{Name: "", Min: 0, Max: 10},
	}
	for i, p := range badCases {
		if _, err := ext.Create(ctx, &v1alpha1.InputNumber{Spec: v1alpha1.InputNumberSpec{ForProvider: p}}); err == nil {
			t.Errorf("Create(bad case %d) error = nil, want validation error", i)
		}
	}
	fake.createErr = errors.New("invalid_format: bad unit")
	fresh := &v1alpha1.InputNumber{Spec: v1alpha1.InputNumberSpec{ForProvider: v1alpha1.InputNumberParameters{Name: "Dup", Min: 0, Max: 1}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "bad unit") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update input_number helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.InputNumber{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
