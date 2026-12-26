package counter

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
	entries   []ha.CounterEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.CounterFields
	updated   []ha.CounterFields
	deleted   []string
}

func (f *fakeClient) ListCounters(_ context.Context) ([]ha.CounterEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateCounter(_ context.Context, fields ha.CounterFields) (*ha.CounterEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.CounterEntry{
		ID: f.nextID, Name: fields.Name, Icon: fields.Icon, Initial: int64Value(fields.Initial, 0),
		Maximum: fields.Maximum, Minimum: fields.Minimum, Restore: boolValue(fields.Restore, true), Step: int64Value(fields.Step, 1),
	}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateCounter(_ context.Context, id string, fields ha.CounterFields) (*ha.CounterEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i] = ha.CounterEntry{
			ID: id, Name: fields.Name, Icon: fields.Icon, Initial: int64Value(fields.Initial, 0),
			Maximum: fields.Maximum, Minimum: fields.Minimum, Restore: boolValue(fields.Restore, true), Step: int64Value(fields.Step, 1),
		}
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteCounter(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func int64Ptr(v int64) *int64 { return &v }
func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }

func TestCounterLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "visits"}
	ext := &external{client: fake}
	cr := &v1alpha1.Counter{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.CounterSpec{ForProvider: v1alpha1.CounterParameters{
			Name: "Visits", Icon: strPtr("mdi:counter"), Initial: int64Ptr(5),
			Maximum: int64Ptr(100), Minimum: int64Ptr(0), Restore: boolPtr(true), Step: int64Ptr(2),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "visits" {
		t.Errorf("external-name = %q, want visits", got)
	}
	if len(fake.created) != 1 || fake.created[0].Maximum == nil || *fake.created[0].Maximum != 100 {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "visits" || cr.Status.AtProvider.Initial != 5 || cr.Status.AtProvider.Step != 2 ||
		cr.Status.AtProvider.Maximum == nil || *cr.Status.AtProvider.Maximum != 100 ||
		cr.Status.AtProvider.Minimum == nil || *cr.Status.AtProvider.Minimum != 0 || !cr.Status.AtProvider.Restore {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: clear bounds and optionals; defaults initial=0, restore=true,
	// step=1 should converge.
	cr.Spec.ForProvider.Initial = nil
	cr.Spec.ForProvider.Maximum = nil
	cr.Spec.ForProvider.Minimum = nil
	cr.Spec.ForProvider.Restore = nil
	cr.Spec.ForProvider.Step = nil
	cr.Spec.ForProvider.Icon = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Maximum != nil || fake.updated[0].Minimum != nil ||
		fake.updated[0].Initial != nil || fake.updated[0].Restore != nil || fake.updated[0].Step != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Initial != 0 || cr.Status.AtProvider.Step != 1 || !cr.Status.AtProvider.Restore ||
		cr.Status.AtProvider.Maximum != nil || cr.Status.AtProvider.Minimum != nil || cr.Status.AtProvider.Icon != nil {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"visits"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestCounterAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.CounterEntry{{
		ID: "existing", Name: "Existing", Initial: 0, Restore: true, Step: 1,
	}}}
	ext := &external{client: fake}
	cr := &v1alpha1.Counter{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec:       v1alpha1.CounterSpec{ForProvider: v1alpha1.CounterParameters{Name: "Existing"}},
	}
	// nil initial/restore/step/max/min match HA defaults 0/true/1/null/null.
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "missing"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	badCases := []v1alpha1.CounterParameters{
		{Name: ""},
		{Name: "Bad", Step: int64Ptr(0)},
		{Name: "Bad", Minimum: int64Ptr(10), Maximum: int64Ptr(5)},
	}
	for i, p := range badCases {
		if _, err := ext.Create(ctx, &v1alpha1.Counter{Spec: v1alpha1.CounterSpec{ForProvider: p}}); err == nil {
			t.Errorf("Create(bad case %d) error = nil, want validation error", i)
		}
	}
	fake.createErr = errors.New("invalid_format: bad step")
	fresh := &v1alpha1.Counter{Spec: v1alpha1.CounterSpec{ForProvider: v1alpha1.CounterParameters{Name: "Dup"}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "bad step") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update counter helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.Counter{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
