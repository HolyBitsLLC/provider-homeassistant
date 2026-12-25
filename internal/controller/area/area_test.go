package area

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

type fakeAreaClient struct {
	areas     []ha.Area
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.AreaFields
	updated   []ha.AreaFields
	deleted   []string
}

func (f *fakeAreaClient) ListAreas(_ context.Context) ([]ha.Area, error) {
	return f.areas, nil
}

func (f *fakeAreaClient) CreateArea(_ context.Context, fields ha.AreaFields) (*ha.Area, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	a := ha.Area{
		AreaID: f.nextID, Name: fields.Name, Aliases: fields.Aliases, FloorID: fields.FloorID, Icon: fields.Icon,
		Labels: fields.Labels, Picture: fields.Picture, TemperatureEntityID: fields.TemperatureEntityID, HumidityEntityID: fields.HumidityEntityID,
	}
	f.areas = append(f.areas, a)
	cp := a
	return &cp, nil
}

func (f *fakeAreaClient) UpdateArea(_ context.Context, areaID string, fields ha.AreaFields) (*ha.Area, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.areas {
		if f.areas[i].AreaID != areaID {
			continue
		}
		f.areas[i].Name = fields.Name
		f.areas[i].Aliases = fields.Aliases
		f.areas[i].FloorID = fields.FloorID
		f.areas[i].Icon = fields.Icon
		f.areas[i].Labels = fields.Labels
		f.areas[i].Picture = fields.Picture
		f.areas[i].TemperatureEntityID = fields.TemperatureEntityID
		f.areas[i].HumidityEntityID = fields.HumidityEntityID
		cp := f.areas[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeAreaClient) DeleteArea(_ context.Context, areaID string) error {
	f.deleted = append(f.deleted, areaID)
	return f.deleteErr
}

func strPtr(s string) *string { return &s }

func TestAreaLifecycle(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeAreaClient{nextID: "living-room"}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.Area{
		ObjectMeta: metav1.ObjectMeta{Name: "living-room"},
		Spec: v1alpha1.AreaSpec{ForProvider: v1alpha1.AreaParameters{
			Name:                "Living Room",
			Aliases:             []string{"Lounge", "Den"},
			FloorID:             strPtr("ground"),
			Icon:                strPtr("mdi:sofa"),
			Labels:              []string{"public"},
			TemperatureEntityID: strPtr("sensor.living_temp"),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "living-room" {
		t.Errorf("external-name = %q, want living-room", got)
	}
	if len(fakeClient.created) != 1 || fakeClient.created[0].Name != "Living Room" {
		t.Errorf("create calls = %+v", fakeClient.created)
	}
	if cr.Status.AtProvider.AreaID != "living-room" || cr.Status.AtProvider.Icon == nil || *cr.Status.AtProvider.Icon != "mdi:sofa" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Set order on aliases/labels should not cause drift.
	fakeClient.areas[0].Aliases = []string{"Den", "Lounge"}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(reordered aliases) = %+v, %v; want up to date", obs, err)
	}

	// Drift: rename and clear optional fields.
	fakeClient.areas[0].Aliases = []string{"Lounge", "Den"}
	cr.Spec.ForProvider.Name = "Lounge"
	cr.Spec.ForProvider.FloorID = nil
	cr.Spec.ForProvider.Icon = nil
	cr.Spec.ForProvider.Picture = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fakeClient.updated) != 1 || fakeClient.updated[0].FloorID != nil || fakeClient.updated[0].Icon != nil {
		t.Errorf("update calls = %+v", fakeClient.updated)
	}
	if cr.Status.AtProvider.Name != "Lounge" || cr.Status.AtProvider.FloorID != nil || cr.Status.AtProvider.Icon != nil {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fakeClient.deleted, []string{"living-room"}) {
		t.Errorf("deleted = %v", fakeClient.deleted)
	}
}

func TestAreaAdoptionNotFoundAndErrors(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeAreaClient{areas: []ha.Area{{
		AreaID: "kitchen", Name: "Kitchen", Aliases: []string{"Cook"}, Labels: nil,
	}}}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.Area{
		ObjectMeta: metav1.ObjectMeta{Name: "kitchen", Annotations: map[string]string{"crossplane.io/external-name": "kitchen"}},
		Spec: v1alpha1.AreaSpec{ForProvider: v1alpha1.AreaParameters{
			Name:    "Kitchen",
			Aliases: []string{"Cook"},
		}},
	}
	// nil labels in HA match empty/nil labels in spec.
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}

	cr.Annotations["crossplane.io/external-name"] = "garage"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	fakeClient.deleteErr = errors.New("cannot delete area: boom")
	if _, err := ext.Delete(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot delete area") {
		t.Fatalf("Delete() error = %v", err)
	}
	noName := &v1alpha1.Area{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
