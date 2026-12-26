package floor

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

type fakeFloorClient struct {
	floors    []ha.FloorEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.FloorFields
	updated   []ha.FloorFields
	deleted   []string
}

func cloneFloor(f ha.FloorEntry) ha.FloorEntry {
	cp := f
	cp.Aliases = append([]string(nil), f.Aliases...)
	if f.Icon != nil {
		v := *f.Icon
		cp.Icon = &v
	}
	if f.Level != nil {
		v := *f.Level
		cp.Level = &v
	}
	return cp
}

func (f *fakeFloorClient) ListFloors(_ context.Context) ([]ha.FloorEntry, error) {
	out := make([]ha.FloorEntry, len(f.floors))
	for i := range f.floors {
		out[i] = cloneFloor(f.floors[i])
	}
	return out, nil
}

func (f *fakeFloorClient) CreateFloor(_ context.Context, fields ha.FloorFields) (*ha.FloorEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	entry := ha.FloorEntry{FloorID: f.nextID, Name: fields.Name, Aliases: fields.Aliases, Icon: fields.Icon, Level: fields.Level}
	f.floors = append(f.floors, cloneFloor(entry))
	cp := cloneFloor(entry)
	return &cp, nil
}

func (f *fakeFloorClient) UpdateFloor(_ context.Context, floorID string, fields ha.FloorFields) (*ha.FloorEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.floors {
		if f.floors[i].FloorID != floorID {
			continue
		}
		f.floors[i].Name = fields.Name
		f.floors[i].Aliases = fields.Aliases
		f.floors[i].Icon = fields.Icon
		f.floors[i].Level = fields.Level
		cp := cloneFloor(f.floors[i])
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeFloorClient) DeleteFloor(_ context.Context, floorID string) error {
	f.deleted = append(f.deleted, floorID)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	for i := range f.floors {
		if f.floors[i].FloorID == floorID {
			f.floors = append(f.floors[:i], f.floors[i+1:]...)
			break
		}
	}
	return nil
}

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func TestFloorLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeFloorClient{nextID: "ground"}
	ext := &external{client: fake}
	cr := &v1alpha1.Floor{
		ObjectMeta: metav1.ObjectMeta{Name: "ground", Namespace: "crossplane-system"},
		Spec: v1alpha1.FloorSpec{ForProvider: v1alpha1.FloorParameters{
			Name: "Ground Floor", Aliases: []string{"Ground", "EG"}, Icon: strPtr("mdi:home-floor-g"), Level: intPtr(0),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "ground" {
		t.Errorf("external-name = %q, want ground", meta.GetExternalName(cr))
	}
	if cr.Status.AtProvider.FloorID != "ground" || cr.Status.AtProvider.Name != "Ground Floor" || cr.Status.AtProvider.Level == nil || *cr.Status.AtProvider.Level != 0 {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Reordered aliases are not drift; a level of nil vs 0 is drift.
	fake.floors[0].Aliases = []string{"EG", "Ground"}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(reordered aliases) = %+v, %v; want up to date", obs, err)
	}
	cr.Spec.ForProvider.Level = nil
	cr.Spec.ForProvider.Aliases = []string{"EG"}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Level != nil || !reflect.DeepEqual(fake.updated[0].Aliases, []string{"EG"}) {
		t.Errorf("update fields = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Level != nil {
		t.Errorf("status level = %v, want nil", cr.Status.AtProvider.Level)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"ground"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestFloorAdoptionNotFoundAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeFloorClient{floors: []ha.FloorEntry{{
		FloorID: "attic", Name: "Attic", Aliases: []string{"Loft"}, Level: intPtr(2),
	}}}
	ext := &external{client: fake}
	cr := &v1alpha1.Floor{
		ObjectMeta: metav1.ObjectMeta{
			Name: "attic", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "attic"},
		},
		Spec: v1alpha1.FloorSpec{ForProvider: v1alpha1.FloorParameters{
			Name: "Attic", Aliases: []string{"Loft"}, Level: intPtr(2),
		}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "basement"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	// Duplicate name error from HA is surfaced clearly and external-name is
	// not set.
	fake.createErr = errors.New("invalid_info: The name Attic (attic) is already in use")
	fresh := &v1alpha1.Floor{
		ObjectMeta: metav1.ObjectMeta{Name: "attic2", Namespace: "crossplane-system"},
		Spec:       v1alpha1.FloorSpec{ForProvider: v1alpha1.FloorParameters{Name: "Attic"}},
	}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("Create(duplicate) error = %v, want HA duplicate error", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}

	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update floor") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.Floor{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
