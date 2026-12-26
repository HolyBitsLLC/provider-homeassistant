package inputboolean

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
	entries   []ha.InputBooleanEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.InputBooleanFields
	updated   []ha.InputBooleanFields
	deleted   []string
}

func (f *fakeClient) ListInputBooleans(_ context.Context) ([]ha.InputBooleanEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateInputBoolean(_ context.Context, fields ha.InputBooleanFields) (*ha.InputBooleanEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.InputBooleanEntry{ID: f.nextID, Name: fields.Name, Initial: fields.Initial, Icon: fields.Icon}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateInputBoolean(_ context.Context, id string, fields ha.InputBooleanFields) (*ha.InputBooleanEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i].Name = fields.Name
		f.entries[i].Initial = fields.Initial
		f.entries[i].Icon = fields.Icon
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteInputBoolean(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }

func TestInputBooleanLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "flag"}
	ext := &external{client: fake}
	cr := &v1alpha1.InputBoolean{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.InputBooleanSpec{ForProvider: v1alpha1.InputBooleanParameters{
			Name: "Flag", Initial: boolPtr(true), Icon: strPtr("mdi:toggle-switch"),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "flag" {
		t.Errorf("external-name = %q, want Home Assistant returned id flag", got)
	}
	if len(fake.created) != 1 || fake.created[0].Name != "Flag" {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "flag" || cr.Status.AtProvider.Name != "Flag" ||
		cr.Status.AtProvider.Initial == nil || !*cr.Status.AtProvider.Initial ||
		cr.Status.AtProvider.Icon == nil || *cr.Status.AtProvider.Icon != "mdi:toggle-switch" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: rename and clear optional fields.
	cr.Spec.ForProvider.Name = "Renamed"
	cr.Spec.ForProvider.Initial = nil
	cr.Spec.ForProvider.Icon = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Name != "Renamed" || fake.updated[0].Initial != nil || fake.updated[0].Icon != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Name != "Renamed" || cr.Status.AtProvider.Initial != nil || cr.Status.AtProvider.Icon != nil {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"flag"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestInputBooleanAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.InputBooleanEntry{{ID: "existing", Name: "Existing", Initial: boolPtr(false), Icon: strPtr("mdi:check")}}}
	ext := &external{client: fake}
	cr := &v1alpha1.InputBoolean{
		ObjectMeta: metav1.ObjectMeta{
			Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"},
		},
		Spec: v1alpha1.InputBooleanSpec{ForProvider: v1alpha1.InputBooleanParameters{
			Name: "Existing", Initial: boolPtr(false), Icon: strPtr("mdi:check"),
		}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "missing"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	if _, err := ext.Create(ctx, &v1alpha1.InputBoolean{Spec: v1alpha1.InputBooleanSpec{ForProvider: v1alpha1.InputBooleanParameters{Name: " "}}}); err == nil {
		t.Fatal("Create(empty name) error = nil, want validation error")
	}
	fake.createErr = errors.New("invalid_format: name already in use")
	fresh := &v1alpha1.InputBoolean{Spec: v1alpha1.InputBooleanSpec{ForProvider: v1alpha1.InputBooleanParameters{Name: "Existing"}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("Create(duplicate) error = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update input_boolean helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	if _, err := ext.Update(ctx, &v1alpha1.InputBoolean{ObjectMeta: metav1.ObjectMeta{Name: "x"}, Spec: cr.Spec}); err == nil {
		t.Fatalf("Update(no external-name) error = nil, want error")
	}
	noName := &v1alpha1.InputBoolean{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
