package entitylabel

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

func cloneEntry(e *ha.EntityRegistryEntry) *ha.EntityRegistryEntry {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Labels = append([]string(nil), e.Labels...)
	return &cp
}

type fakeEntityClient struct {
	entries          map[string]*ha.EntityRegistryEntry
	updates          []ha.EntityRegistryUpdate
	getErr           error
	updateErr        error
	dropMissingLabel bool
}

func (f *fakeEntityClient) GetEntityRegistryEntry(_ context.Context, entityID string) (*ha.EntityRegistryEntry, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	e, ok := f.entries[entityID]
	if !ok {
		return nil, ha.ErrNotFound
	}
	return cloneEntry(e), nil
}

func (f *fakeEntityClient) UpdateEntityRegistryEntry(_ context.Context, entityID string, update ha.EntityRegistryUpdate) (*ha.EntityRegistryEntry, error) {
	f.updates = append(f.updates, update)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	e, ok := f.entries[entityID]
	if !ok {
		return nil, ha.ErrNotFound
	}
	if update.Labels != nil {
		labels := append([]string(nil), (*update.Labels)...)
		if f.dropMissingLabel {
			labels = slices.DeleteFunc(labels, func(l string) bool { return l == "missing-label" })
		}
		e.Labels = labels
	}
	return cloneEntry(e), nil
}

func TestEntityLabelLifecyclePreservesOtherLabels(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEntityClient{entries: map[string]*ha.EntityRegistryEntry{
		"light.kitchen": {EntityID: "light.kitchen", ID: "ent-1", Labels: []string{"l-existing", "l-other"}},
	}}
	ext := &external{client: fake}
	cr := &v1alpha1.EntityLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "kitchen-important", Namespace: "crossplane-system"},
		Spec: v1alpha1.EntityLabelSpec{ForProvider: v1alpha1.EntityLabelParameters{
			EntityID: "light.kitchen", LabelID: "l-new",
		}},
	}

	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "light.kitchen/l-new" {
		t.Errorf("external-name = %q", meta.GetExternalName(cr))
	}
	if got := strings.Join(fake.entries["light.kitchen"].Labels, ","); got != "l-existing,l-other,l-new" {
		t.Errorf("labels after create = %q, want l-existing,l-other,l-new", got)
	}
	if len(fake.updates) != 1 || fake.updates[0].Labels == nil {
		t.Fatalf("updates = %+v", fake.updates)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists+up-to-date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready not Available")
	}
	if cr.Status.AtProvider.EntityID != "light.kitchen" || cr.Status.AtProvider.LabelID != "l-new" || len(cr.Status.AtProvider.Labels) != 3 {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	// Create is idempotent when label already present.
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create(idempotent) error: %v", err)
	}
	if len(fake.updates) != 1 {
		t.Errorf("idempotent create issued extra update: %d", len(fake.updates))
	}

	// External drift removes the label (while adding another label).
	fake.entries["light.kitchen"].Labels = []string{"l-existing", "l-concurrent"}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if got := strings.Join(fake.entries["light.kitchen"].Labels, ","); got != "l-existing,l-concurrent,l-new" {
		t.Errorf("labels after update = %q, want l-existing,l-concurrent,l-new", got)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v", obs, err)
	}

	// Delete removes only our label, preserving all others.
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if got := strings.Join(fake.entries["light.kitchen"].Labels, ","); got != "l-existing,l-concurrent" {
		t.Errorf("labels after delete = %q, want l-existing,l-concurrent", got)
	}
	// Delete is a no-op when label or entity is already absent.
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(absent label) error: %v", err)
	}
	fake.entries = map[string]*ha.EntityRegistryEntry{}
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(absent entity) error: %v", err)
	}
}

func TestEntityLabelAdoptionErrorsAndMissingLabel(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEntityClient{entries: map[string]*ha.EntityRegistryEntry{
		"light.kitchen": {EntityID: "light.kitchen", Labels: []string{"l1"}},
	}}
	ext := &external{client: fake}

	adopt := &v1alpha1.EntityLabel{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopt", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "light.kitchen/l1"},
		},
		Spec: v1alpha1.EntityLabelSpec{ForProvider: v1alpha1.EntityLabelParameters{EntityID: "light.kitchen", LabelID: "l1"}},
	}
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists+up-to-date", obs, err)
	}
	fake.entries["light.kitchen"].Labels = nil
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt drift) = %+v, %v; want exists+drift", obs, err)
	}
	if _, err := ext.Update(ctx, adopt); err != nil {
		t.Fatalf("Update(adopt) error: %v", err)
	}
	if got := strings.Join(fake.entries["light.kitchen"].Labels, ","); got != "l1" {
		t.Errorf("labels = %q, want l1", got)
	}

	// External-name mismatch and malformed external-name.
	adopt.Annotations["crossplane.io/external-name"] = "light.kitchen/other"
	if _, err := ext.Observe(ctx, adopt); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("Observe(mismatch) error = %v", err)
	}
	adopt.Annotations["crossplane.io/external-name"] = "bad-name"
	if _, err := ext.Observe(ctx, adopt); err == nil {
		t.Fatalf("Observe(malformed) error = nil")
	}
	if _, err := ext.Delete(ctx, adopt); err == nil {
		t.Fatalf("Delete(malformed external-name) error = nil")
	}

	// Missing entity cannot be labeled.
	missing := &v1alpha1.EntityLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "missing", Namespace: "crossplane-system"},
		Spec:       v1alpha1.EntityLabelSpec{ForProvider: v1alpha1.EntityLabelParameters{EntityID: "light.missing", LabelID: "l1"}},
	}
	if _, err := ext.Create(ctx, missing); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("Create(missing entity) error = %v", err)
	}
	if meta.GetExternalName(missing) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(missing))
	}

	// HA filters unknown label IDs; the controller must surface an error rather
	// than hot-loop silently.
	fake.dropMissingLabel = true
	badLabel := &v1alpha1.EntityLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "bad", Namespace: "crossplane-system"},
		Spec:       v1alpha1.EntityLabelSpec{ForProvider: v1alpha1.EntityLabelParameters{EntityID: "light.kitchen", LabelID: "missing-label"}},
	}
	if _, err := ext.Create(ctx, badLabel); err == nil || !strings.Contains(err.Error(), "did not retain") {
		t.Fatalf("Create(unknown label) error = %v", err)
	}
	if meta.GetExternalName(badLabel) != "" {
		t.Errorf("external-name set on dropped label: %q", meta.GetExternalName(badLabel))
	}

	// Validation and API errors.
	if _, err := ext.Observe(ctx, &v1alpha1.EntityLabel{ObjectMeta: metav1.ObjectMeta{Name: "x"}}); err == nil {
		t.Fatalf("Observe(empty spec) error = nil")
	}
	fake.getErr = errors.New("boom")
	if _, err := ext.Observe(ctx, adopt); err == nil {
		t.Fatalf("Observe(error) = nil")
	}
	fake.getErr = nil
	if _, err := ext.Update(ctx, &v1alpha1.EntityLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "x"},
		Spec:       v1alpha1.EntityLabelSpec{ForProvider: v1alpha1.EntityLabelParameters{EntityID: "light.kitchen", LabelID: "l1"}},
	}); err == nil {
		t.Fatalf("Update(no external-name) error = nil")
	}
	if _, err := ext.Create(ctx, &v1alpha1.EntityLabel{
		ObjectMeta: metav1.ObjectMeta{Name: "x"},
		Spec:       v1alpha1.EntityLabelSpec{ForProvider: v1alpha1.EntityLabelParameters{EntityID: "light.kitchen"}},
	}); err == nil {
		t.Fatalf("Create(no labelId) error = nil")
	}
	noExt := &v1alpha1.EntityLabel{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noExt); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}

func TestParseExternalName(t *testing.T) {
	if got := ExternalName("light.kitchen", "l1"); got != "light.kitchen/l1" {
		t.Errorf("ExternalName = %q", got)
	}
	e, l, err := ParseExternalName("light.kitchen/l1")
	if err != nil || e != "light.kitchen" || l != "l1" {
		t.Errorf("ParseExternalName = %q, %q, %v", e, l, err)
	}
	for _, bad := range []string{"", "a", "/l1", "a/", "a/b/c"} {
		if _, _, err := ParseExternalName(bad); err == nil {
			t.Errorf("ParseExternalName(%q) error = nil, want error", bad)
		}
	}
}
