package inputselect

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
	entries   []ha.InputSelectEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.InputSelectFields
	updated   []ha.InputSelectFields
	deleted   []string
}

func (f *fakeClient) ListInputSelects(_ context.Context) ([]ha.InputSelectEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateInputSelect(_ context.Context, fields ha.InputSelectFields) (*ha.InputSelectEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.InputSelectEntry{ID: f.nextID, Name: fields.Name, Options: copyStrings(fields.Options), Initial: fields.Initial, Icon: fields.Icon}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateInputSelect(_ context.Context, id string, fields ha.InputSelectFields) (*ha.InputSelectEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i].Name = fields.Name
		f.entries[i].Options = copyStrings(fields.Options)
		f.entries[i].Initial = fields.Initial
		f.entries[i].Icon = fields.Icon
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteInputSelect(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func strPtr(v string) *string { return &v }

func TestInputSelectLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "house-mode"}
	ext := &external{client: fake}
	cr := &v1alpha1.InputSelect{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.InputSelectSpec{ForProvider: v1alpha1.InputSelectParameters{
			Name: "House Mode", Options: []string{"home", "away", "night"}, Initial: strPtr("home"), Icon: strPtr("mdi:home"),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "house-mode" {
		t.Errorf("external-name = %q, want house-mode", got)
	}
	if len(fake.created) != 1 || !reflect.DeepEqual(fake.created[0].Options, []string{"home", "away", "night"}) {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "house-mode" || !reflect.DeepEqual(cr.Status.AtProvider.Options, []string{"home", "away", "night"}) ||
		cr.Status.AtProvider.Initial == nil || *cr.Status.AtProvider.Initial != "home" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: options change order and initial clears.
	cr.Spec.ForProvider.Options = []string{"away", "home"}
	cr.Spec.ForProvider.Initial = nil
	cr.Spec.ForProvider.Icon = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Initial != nil || fake.updated[0].Icon != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Initial != nil || !reflect.DeepEqual(cr.Status.AtProvider.Options, []string{"away", "home"}) {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"house-mode"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestInputSelectAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.InputSelectEntry{{ID: "existing", Name: "Existing", Options: []string{"a", "b"}, Initial: strPtr("a")}}}
	ext := &external{client: fake}
	cr := &v1alpha1.InputSelect{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec:       v1alpha1.InputSelectSpec{ForProvider: v1alpha1.InputSelectParameters{Name: "Existing", Options: []string{"a", "b"}, Initial: strPtr("a")}},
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

	badCases := []v1alpha1.InputSelectParameters{
		{Name: "Bad"},
		{Name: "Bad", Options: []string{"a", "a"}},
		{Name: "Bad", Options: []string{"a"}, Initial: strPtr("b")},
		{Name: " ", Options: []string{"a"}},
	}
	for i, p := range badCases {
		if _, err := ext.Create(ctx, &v1alpha1.InputSelect{Spec: v1alpha1.InputSelectSpec{ForProvider: p}}); err == nil {
			t.Errorf("Create(bad case %d) error = nil, want validation error", i)
		}
	}
	fake.createErr = errors.New("invalid_format: duplicate options")
	fresh := &v1alpha1.InputSelect{Spec: v1alpha1.InputSelectSpec{ForProvider: v1alpha1.InputSelectParameters{Name: "Dup", Options: []string{"x"}}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "duplicate options") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update input_select helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.InputSelect{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
