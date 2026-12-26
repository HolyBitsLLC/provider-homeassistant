package inputbutton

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
	entries   []ha.InputButtonEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.InputButtonFields
	updated   []ha.InputButtonFields
	deleted   []string
}

func (f *fakeClient) ListInputButtons(_ context.Context) ([]ha.InputButtonEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateInputButton(_ context.Context, fields ha.InputButtonFields) (*ha.InputButtonEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.InputButtonEntry{ID: f.nextID, Name: fields.Name, Icon: fields.Icon}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateInputButton(_ context.Context, id string, fields ha.InputButtonFields) (*ha.InputButtonEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i].Name = fields.Name
		f.entries[i].Icon = fields.Icon
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteInputButton(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func strPtr(v string) *string { return &v }

func TestInputButtonLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "doorbell"}
	ext := &external{client: fake}
	cr := &v1alpha1.InputButton{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec:       v1alpha1.InputButtonSpec{ForProvider: v1alpha1.InputButtonParameters{Name: "Doorbell", Icon: strPtr("mdi:bell")}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "doorbell" {
		t.Errorf("external-name = %q, want doorbell", got)
	}
	if len(fake.created) != 1 || fake.created[0].Name != "Doorbell" {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "doorbell" || cr.Status.AtProvider.Name != "Doorbell" ||
		cr.Status.AtProvider.Icon == nil || *cr.Status.AtProvider.Icon != "mdi:bell" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	cr.Spec.ForProvider.Name = "Front Doorbell"
	cr.Spec.ForProvider.Icon = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Name != "Front Doorbell" || fake.updated[0].Icon != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Icon != nil || cr.Status.AtProvider.Name != "Front Doorbell" {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"doorbell"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestInputButtonAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.InputButtonEntry{{ID: "existing", Name: "Existing", Icon: strPtr("mdi:gesture-tap-button")}}}
	ext := &external{client: fake}
	cr := &v1alpha1.InputButton{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec:       v1alpha1.InputButtonSpec{ForProvider: v1alpha1.InputButtonParameters{Name: "Existing", Icon: strPtr("mdi:gesture-tap-button")}},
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

	if _, err := ext.Create(ctx, &v1alpha1.InputButton{Spec: v1alpha1.InputButtonSpec{ForProvider: v1alpha1.InputButtonParameters{Name: ""}}}); err == nil {
		t.Fatal("Create(empty name) error = nil, want validation error")
	}
	fake.createErr = errors.New("invalid_format: duplicate")
	fresh := &v1alpha1.InputButton{Spec: v1alpha1.InputButtonSpec{ForProvider: v1alpha1.InputButtonParameters{Name: "Dup"}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("Create(duplicate) error = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update input_button helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.InputButton{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
