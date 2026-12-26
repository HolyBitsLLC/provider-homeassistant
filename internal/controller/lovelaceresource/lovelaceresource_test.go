package lovelaceresource

import (
	"context"
	"errors"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeLovelaceResourceClient struct {
	mode          string
	resources     map[string]*ha.LovelaceResourceEntry
	nextID        string
	created       []ha.LovelaceResourceFields
	updated       []ha.LovelaceResourceFields
	deleted       []string
	infoErr       error
	listErr       error
	createErr     error
	updateErr     error
	deleteErr     error
	createEmptyID bool
}

func (f *fakeLovelaceResourceClient) GetLovelaceInfo(_ context.Context) (string, error) {
	if f.infoErr != nil {
		return "", f.infoErr
	}
	if f.mode == "" {
		return ha.LovelaceModeStorage, nil
	}
	return f.mode, nil
}

func (f *fakeLovelaceResourceClient) ListLovelaceResources(_ context.Context) ([]ha.LovelaceResourceEntry, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]ha.LovelaceResourceEntry, 0, len(f.resources))
	for _, r := range f.resources {
		out = append(out, *r)
	}
	return out, nil
}

func (f *fakeLovelaceResourceClient) CreateLovelaceResource(_ context.Context, fields ha.LovelaceResourceFields) (*ha.LovelaceResourceEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	if f.createEmptyID {
		return &ha.LovelaceResourceEntry{}, nil
	}
	id := f.nextID
	if id == "" {
		id = "r-new"
	}
	if f.resources == nil {
		f.resources = map[string]*ha.LovelaceResourceEntry{}
	}
	entry := &ha.LovelaceResourceEntry{ID: id, URL: fields.URL, Type: fields.ResType}
	f.resources[id] = entry
	cp := *entry
	return &cp, nil
}

func (f *fakeLovelaceResourceClient) UpdateLovelaceResource(_ context.Context, resourceID string, fields ha.LovelaceResourceFields) (*ha.LovelaceResourceEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	entry, ok := f.resources[resourceID]
	if !ok {
		return nil, errors.New("not_found")
	}
	entry.URL = fields.URL
	entry.Type = fields.ResType
	cp := *entry
	return &cp, nil
}

func (f *fakeLovelaceResourceClient) DeleteLovelaceResource(_ context.Context, resourceID string) error {
	f.deleted = append(f.deleted, resourceID)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.resources, resourceID)
	return nil
}

func newCR(url, resType string) *v1alpha1.LovelaceResource {
	return &v1alpha1.LovelaceResource{
		ObjectMeta: metav1.ObjectMeta{Name: "card", Namespace: "crossplane-system"},
		Spec: v1alpha1.LovelaceResourceSpec{ForProvider: v1alpha1.LovelaceResourceParameters{
			URL: url, ResType: resType,
		}},
	}
}

func TestLovelaceResourceLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeLovelaceResourceClient{resources: map[string]*ha.LovelaceResourceEntry{}, nextID: "r1"}
	ext := &external{client: fake}
	cr := newCR("/local/card.js", "module")

	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "r1" {
		t.Errorf("external-name = %q, want r1", meta.GetExternalName(cr))
	}
	if len(fake.created) != 1 || fake.created[0].URL != "/local/card.js" || fake.created[0].ResType != "module" {
		t.Errorf("created = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "r1" || cr.Status.AtProvider.URL != "/local/card.js" || cr.Status.AtProvider.ResType != "module" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists+up-to-date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready not Available")
	}

	// Drift on URL and type.
	cr.Spec.ForProvider.URL = "/local/card-v2.css"
	cr.Spec.ForProvider.ResType = "css"
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].URL != "/local/card-v2.css" || fake.updated[0].ResType != "css" {
		t.Errorf("updated = %+v", fake.updated)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v", obs, err)
	}
	if cr.Status.AtProvider.ResType != "css" {
		t.Errorf("status resType = %q", cr.Status.AtProvider.ResType)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "r1" {
		t.Errorf("deleted = %v", fake.deleted)
	}
	if _, ok := fake.resources["r1"]; ok {
		t.Errorf("resource still present after delete")
	}
}

func TestLovelaceResourceAdoptionLookupAndAdoptionAnnotation(t *testing.T) {
	ctx := context.Background()
	fake := &fakeLovelaceResourceClient{resources: map[string]*ha.LovelaceResourceEntry{
		"r9": {ID: "r9", URL: "/hacsfiles/existing.js", Type: "js"},
	}, nextID: "r-new"}
	ext := &external{client: fake}

	// Fresh resource with matching existing URL+type is adopted on Create
	// without issuing lovelace/resources/create.
	cr := newCR("/hacsfiles/existing.js", "js")
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create(adopt lookup) error: %v", err)
	}
	if meta.GetExternalName(cr) != "r9" {
		t.Errorf("external-name = %q, want r9", meta.GetExternalName(cr))
	}
	if len(fake.created) != 0 {
		t.Errorf("Create called lovelace/resources/create despite existing resource: %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "r9" || cr.Status.AtProvider.URL != "/hacsfiles/existing.js" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopted) = %+v, %v", obs, err)
	}

	// External-name adoption annotation works for drift detection.
	adopt := newCR("/hacsfiles/existing.js", "js")
	adopt.Annotations = map[string]string{"crossplane.io/external-name": "r9"}
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt annotation) = %+v, %v", obs, err)
	}
	adopt.Spec.ForProvider.URL = "/hacsfiles/changed.js"
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt drift) = %+v, %v", obs, err)
	}
	if _, err := ext.Update(ctx, adopt); err != nil {
		t.Fatalf("Update(adopt) error: %v", err)
	}
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt converged) = %+v, %v", obs, err)
	}

	// If an explicit external-name is set but missing in Home Assistant, Create
	// creates a replacement rather than adopting another matching URL+type.
	replacement := newCR("/hacsfiles/existing.js", "js")
	replacement.Annotations = map[string]string{"crossplane.io/external-name": "missing-id"}
	if obs, err := ext.Observe(ctx, replacement); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(missing explicit id) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, replacement); err != nil {
		t.Fatalf("Create(replacement) error: %v", err)
	}
	if len(fake.created) != 1 || meta.GetExternalName(replacement) != "r-new" {
		t.Errorf("replacement create: created=%v external-name=%q", fake.created, meta.GetExternalName(replacement))
	}
	fake.created = nil
	delete(fake.resources, "r-new")

	// Same URL with a different type is a conflict, not silently adopted or
	// duplicated.
	fake.resources["r9"].URL = "/hacsfiles/existing.js"
	fake.resources["r9"].Type = "js"
	conflict := newCR("/hacsfiles/existing.js", "module")
	if _, err := ext.Create(ctx, conflict); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("Create(URL conflict) error = %v", err)
	}
	if meta.GetExternalName(conflict) != "" {
		t.Errorf("external-name set on conflict: %q", meta.GetExternalName(conflict))
	}
}

func TestLovelaceResourceYAMLModeValidationAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeLovelaceResourceClient{mode: ha.LovelaceModeYAML, resources: map[string]*ha.LovelaceResourceEntry{
		"r1": {ID: "r1", URL: "/local/a.js", Type: "js"},
	}}
	ext := &external{client: fake}
	cr := newCR("/local/a.js", "js")
	cr.Annotations = map[string]string{"crossplane.io/external-name": "r1"}
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "YAML") {
		t.Fatalf("Observe(YAML mode) error = %v", err)
	}
	if _, err := ext.Create(ctx, cr); err == nil || !strings.Contains(err.Error(), "YAML") {
		t.Fatalf("Create(YAML mode) error = %v", err)
	}
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "YAML") {
		t.Fatalf("Update(YAML mode) error = %v", err)
	}
	// Delete in YAML mode is a safe no-op that never calls the delete command.
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(YAML mode) error: %v", err)
	}
	if len(fake.created) != 0 || len(fake.updated) != 0 || len(fake.deleted) != 0 {
		t.Errorf("mutating calls in YAML mode: created=%v updated=%v deleted=%v", fake.created, fake.updated, fake.deleted)
	}
	fake.mode = ha.LovelaceModeStorage

	// Spec validation and errors.
	if _, err := ext.Observe(ctx, newCR("/local/a.js", "bad")); err == nil {
		t.Fatalf("Observe(bad resType) error = nil")
	}
	if _, err := ext.Observe(ctx, newCR("", "js")); err == nil {
		t.Fatalf("Observe(empty url) error = nil")
	}
	fake.createErr = errors.New("invalid_format")
	fresh := newCR("/local/new.js", "module")
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "invalid_format") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.createErr = nil
	fake.createEmptyID = true
	fresh2 := newCR("/local/new2.js", "module")
	if _, err := ext.Create(ctx, fresh2); err == nil || !strings.Contains(err.Error(), "no resource_id") {
		t.Fatalf("Create(no id) = %v", err)
	}
	fake.createEmptyID = false
	fake.listErr = errors.New("boom")
	if _, err := ext.Observe(ctx, cr); err == nil {
		t.Fatalf("Observe(list error) = nil")
	}
	if _, err := ext.Create(ctx, newCR("/local/x.js", "js")); err == nil {
		t.Fatalf("Create(list error) = nil")
	}
	fake.listErr = nil
	if _, err := ext.Update(ctx, newCR("/local/a.js", "js")); err == nil {
		t.Fatalf("Update(no external-name) error = nil")
	}
	noExt := newCR("/local/a.js", "js")
	if _, err := ext.Delete(ctx, noExt); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
	fake.infoErr = errors.New("boom")
	if _, err := ext.Observe(ctx, cr); err == nil {
		t.Fatalf("Observe(info error) = nil")
	}
	if _, err := ext.Delete(ctx, cr); err == nil {
		t.Fatalf("Delete(info error) = nil")
	}
}
