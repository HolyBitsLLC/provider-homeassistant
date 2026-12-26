package energypreferences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeEnergyClient struct {
	prefs     ha.EnergyPreferences
	getErr    error
	saveErr   error
	updates   []ha.EnergyPreferencesUpdate
	saveCalls int
}

func clonePrefs(p ha.EnergyPreferences) ha.EnergyPreferences {
	if p == nil {
		return nil
	}
	out := make(ha.EnergyPreferences, len(p))
	for k, v := range p {
		out[k] = append(json.RawMessage(nil), v...)
	}
	return out
}

func (f *fakeEnergyClient) GetEnergyPreferences(_ context.Context) (ha.EnergyPreferences, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.prefs == nil {
		return nil, fmt.Errorf("cannot get Home Assistant energy preferences: %w", ha.ErrNotFound)
	}
	return clonePrefs(f.prefs), nil
}

func (f *fakeEnergyClient) SaveEnergyPreferences(_ context.Context, update ha.EnergyPreferencesUpdate) (ha.EnergyPreferences, error) {
	f.updates = append(f.updates, update)
	f.saveCalls++
	if f.saveErr != nil {
		return nil, f.saveErr
	}
	if f.prefs == nil {
		f.prefs = ha.EnergyPreferences{
			"energy_sources":           json.RawMessage(`[]`),
			"device_consumption":       json.RawMessage(`[]`),
			"device_consumption_water": json.RawMessage(`[]`),
			"device_consumption_gas":   json.RawMessage(`[]`),
		}
	}
	if len(update.EnergySources) > 0 {
		f.prefs["energy_sources"] = append(json.RawMessage(nil), update.EnergySources...)
	}
	if len(update.DeviceConsumption) > 0 {
		f.prefs["device_consumption"] = append(json.RawMessage(nil), update.DeviceConsumption...)
	}
	if len(update.DeviceConsumptionWater) > 0 {
		f.prefs["device_consumption_water"] = append(json.RawMessage(nil), update.DeviceConsumptionWater...)
	}
	if len(update.DeviceConsumptionGas) > 0 {
		f.prefs["device_consumption_gas"] = append(json.RawMessage(nil), update.DeviceConsumptionGas...)
	}
	return clonePrefs(f.prefs), nil
}

func rawList(items ...string) *[]apiextensionsv1.JSON {
	list := make([]apiextensionsv1.JSON, len(items))
	for i, item := range items {
		list[i] = apiextensionsv1.JSON{Raw: []byte(item)}
	}
	return &list
}

func newCR() *v1alpha1.EnergyPreferences {
	return &v1alpha1.EnergyPreferences{
		ObjectMeta: metav1.ObjectMeta{Name: "energy", Namespace: "crossplane-system"},
		Spec: v1alpha1.EnergyPreferencesSpec{ForProvider: v1alpha1.EnergyPreferencesParameters{
			EnergySources: rawList(`{"type":"grid","stat_energy_from":"sensor.grid_energy","power_config":{"stat_rate_inverted":"sensor.grid_power"}}`),
			DeviceConsumption: rawList(
				`{"stat_consumption":"sensor.device_energy","name":"Device"}`,
			),
		}},
	}
}

func TestEnergyPreferencesLifecycleAndNormalization(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEnergyClient{}
	ext := &external{client: fake}
	cr := newCR()

	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != ExternalName {
		t.Errorf("external-name = %q, want %q", meta.GetExternalName(cr), ExternalName)
	}
	if fake.saveCalls != 1 {
		t.Fatalf("saveCalls = %d, want 1", fake.saveCalls)
	}
	upd := fake.updates[0]
	if len(upd.EnergySources) == 0 || len(upd.DeviceConsumption) == 0 {
		t.Errorf("Create update missing present fields: %+v", upd)
	}
	if len(upd.DeviceConsumptionWater) != 0 || len(upd.DeviceConsumptionGas) != 0 {
		t.Errorf("Create update sent omitted fields: %+v", upd)
	}
	if cr.Status.AtProvider.EnergySourcesCount != 1 || cr.Status.AtProvider.DeviceConsumptionCount != 1 ||
		cr.Status.AtProvider.DeviceConsumptionWaterCount != 0 || cr.Status.AtProvider.DeviceConsumptionGasCount != 0 {
		t.Errorf("status counts = %+v", cr.Status.AtProvider)
	}
	if cr.Status.AtProvider.PreferencesHash == "" {
		t.Errorf("status preferencesHash is empty")
	}
	initialHash := cr.Status.AtProvider.PreferencesHash

	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists+up-to-date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready not Available")
	}

	// Simulate HA storage normalization: explicit null default keys and a
	// derived top-level stat_rate when power_config is present.
	fake.prefs["energy_sources"] = json.RawMessage(`[{"type":"grid","stat_energy_from":"sensor.grid_energy","stat_cost":null,"stat_compensation":null,"entity_energy_price":null,"number_energy_price":null,"entity_energy_price_export":null,"number_energy_price_export":null,"power_config":{"stat_rate_inverted":"sensor.grid_power"},"stat_rate":"sensor.derived_net_power"}]`)
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(HA normalized) = %+v, %v; want up to date", obs, err)
	}

	// Drift on a managed field.
	cr.Spec.ForProvider.EnergySources = rawList(`{"type":"grid","stat_energy_from":"sensor.grid_energy_v2","power_config":{"stat_rate_inverted":"sensor.grid_power"}}`)
	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	lastUpd := fake.updates[len(fake.updates)-1]
	if len(lastUpd.EnergySources) == 0 || len(lastUpd.DeviceConsumption) == 0 || len(lastUpd.DeviceConsumptionWater) != 0 || len(lastUpd.DeviceConsumptionGas) != 0 {
		t.Errorf("Update sent wrong fields: %+v", lastUpd)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v", obs, err)
	}
	if cr.Status.AtProvider.PreferencesHash == initialHash {
		t.Errorf("preferencesHash did not change after config change")
	}

	// Explicit empty list clears a managed field (not omitted).
	cr.Spec.ForProvider.DeviceConsumption = rawList()
	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(clear drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(clear) error: %v", err)
	}
	clearUpd := fake.updates[len(fake.updates)-1]
	if string(clearUpd.DeviceConsumption) != "[]" {
		t.Errorf("clear update DeviceConsumption = %q, want []", clearUpd.DeviceConsumption)
	}
	if string(fake.prefs["device_consumption"]) != "[]" {
		t.Errorf("fake prefs device_consumption = %q, want []", fake.prefs["device_consumption"])
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after clear) = %+v, %v", obs, err)
	}
	if cr.Status.AtProvider.DeviceConsumptionCount != 0 {
		t.Errorf("status deviceConsumptionCount = %d, want 0", cr.Status.AtProvider.DeviceConsumptionCount)
	}

	// Delete is a no-op that leaves preferences untouched.
	before := clonePrefs(fake.prefs)
	savesBefore := fake.saveCalls
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if fake.saveCalls != savesBefore || !ha.ValuesEqual(rawDecode(t, fake.prefs["energy_sources"]), rawDecode(t, before["energy_sources"])) {
		t.Errorf("Delete modified preferences")
	}
}

func rawDecode(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode raw: %v", err)
	}
	return v
}

func TestEnergyPreferencesOmittedFieldsAndWaterGas(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEnergyClient{}
	ext := &external{client: fake}

	// Fresh resource with no managed fields initializes default empty prefs and
	// never sends any arrays.
	emptyCR := &v1alpha1.EnergyPreferences{
		ObjectMeta: metav1.ObjectMeta{Name: "energy", Namespace: "crossplane-system"},
		Spec:       v1alpha1.EnergyPreferencesSpec{},
	}
	if _, err := ext.Create(ctx, emptyCR); err != nil {
		t.Fatalf("Create(empty) error: %v", err)
	}
	upd := fake.updates[0]
	if len(upd.EnergySources) != 0 || len(upd.DeviceConsumption) != 0 || len(upd.DeviceConsumptionWater) != 0 || len(upd.DeviceConsumptionGas) != 0 {
		t.Errorf("empty Create sent fields: %+v", upd)
	}
	if meta.GetExternalName(emptyCR) != ExternalName {
		t.Errorf("external-name = %q", meta.GetExternalName(emptyCR))
	}
	if len(fake.prefs) != 4 {
		t.Errorf("prefs = %v, want 4 default arrays", fake.prefs)
	}

	// Water and gas map to their pref keys; only present pointer fields are sent.
	all := &v1alpha1.EnergyPreferences{
		ObjectMeta: metav1.ObjectMeta{
			Name: "energy", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": ExternalName},
		},
		Spec: v1alpha1.EnergyPreferencesSpec{ForProvider: v1alpha1.EnergyPreferencesParameters{
			DeviceConsumptionWater: rawList(`{"stat_consumption":"sensor.water"}`),
			DeviceConsumptionGas:   rawList(`{"stat_consumption":"sensor.gas"}`),
		}},
	}
	if obs, err := ext.Observe(ctx, all); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(water/gas) = %+v, %v; want exists+drift", obs, err)
	}
	if _, err := ext.Update(ctx, all); err != nil {
		t.Fatalf("Update(water/gas) error: %v", err)
	}
	last := fake.updates[len(fake.updates)-1]
	if len(last.EnergySources) != 0 || len(last.DeviceConsumption) != 0 {
		t.Errorf("Update sent omitted fields: %+v", last)
	}
	if !strings.Contains(string(last.DeviceConsumptionWater), "sensor.water") || !strings.Contains(string(last.DeviceConsumptionGas), "sensor.gas") {
		t.Errorf("water/gas update = %q / %q", last.DeviceConsumptionWater, last.DeviceConsumptionGas)
	}
	if crObs, err := ext.Observe(ctx, all); err != nil || !crObs.ResourceUpToDate {
		t.Fatalf("Observe(after water/gas) = %+v, %v", crObs, err)
	}
	if all.Status.AtProvider.DeviceConsumptionWaterCount != 1 || all.Status.AtProvider.DeviceConsumptionGasCount != 1 {
		t.Errorf("status counts = %+v", all.Status.AtProvider)
	}

	// A resource with all fields omitted ignores existing preferences entirely.
	unmanaged := &v1alpha1.EnergyPreferences{
		ObjectMeta: metav1.ObjectMeta{
			Name: "energy", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": ExternalName},
		},
		Spec: v1alpha1.EnergyPreferencesSpec{},
	}
	if obs, err := ext.Observe(ctx, unmanaged); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(all omitted) = %+v, %v; want up-to-date", obs, err)
	}
}

func TestEnergyPreferencesNoPrefsValidationAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeEnergyClient{}
	ext := &external{client: fake}
	cr := newCR()
	cr.Annotations = map[string]string{"crossplane.io/external-name": ExternalName}

	// No prefs in HA (not_found) is treated as absent so Create initializes them.
	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(no prefs) = %+v, %v; want not exists", obs, err)
	}

	// Invalid external-name.
	cr.Annotations["crossplane.io/external-name"] = "other"
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("Observe(bad external-name) error = %v", err)
	}
	if _, err := ext.Update(ctx, cr); err == nil {
		t.Fatalf("Update(bad external-name) error = nil")
	}
	cr.Annotations["crossplane.io/external-name"] = ExternalName

	// Invalid element must be a JSON object (never echoed).
	bad := &v1alpha1.EnergyPreferences{
		ObjectMeta: metav1.ObjectMeta{Name: "bad", Namespace: "crossplane-system"},
		Spec: v1alpha1.EnergyPreferencesSpec{ForProvider: v1alpha1.EnergyPreferencesParameters{
			EnergySources: rawList(`"secret-looking-string"`),
		}},
	}
	if _, err := ext.Observe(ctx, bad); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Fatalf("Observe(non-object element) error = %v", err)
	}
	if strings.Contains(errString(ext, bad), "secret-looking-string") {
		t.Errorf("validation error echoed element value")
	}

	// Get error surfaces.
	fake.getErr = errors.New("boom")
	if _, err := ext.Observe(ctx, cr); err == nil {
		t.Fatalf("Observe(get error) = nil")
	}
	fake.getErr = nil

	// Save error on Create does not set external-name; on Update surfaces.
	fake.saveErr = errors.New("invalid_format: bad prefs")
	fresh := newCR()
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "invalid_format") {
		t.Fatalf("Create(save error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.saveErr = nil
	if _, err := ext.Create(ctx, fresh); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	fake.saveErr = errors.New("invalid_format")
	if _, err := ext.Update(ctx, fresh); err == nil {
		t.Fatalf("Update(save error) = nil")
	}
	if _, err := ext.Update(ctx, &v1alpha1.EnergyPreferences{ObjectMeta: metav1.ObjectMeta{Name: "x"}}); err == nil {
		t.Fatalf("Update(no external-name) error = nil")
	}
	if _, err := ext.Delete(ctx, fresh); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
}

func errString(e *external, cr *v1alpha1.EnergyPreferences) string {
	_, err := e.Observe(context.Background(), cr)
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestEnergyPreferencesEmptyPointerSliceSendsEmptyArray(t *testing.T) {
	empty := &[]apiextensionsv1.JSON{}
	cr := &v1alpha1.EnergyPreferences{
		ObjectMeta: metav1.ObjectMeta{Name: "energy", Namespace: "crossplane-system"},
		Spec: v1alpha1.EnergyPreferencesSpec{ForProvider: v1alpha1.EnergyPreferencesParameters{
			EnergySources:          empty,
			DeviceConsumption:      empty,
			DeviceConsumptionGas:   empty,
			DeviceConsumptionWater: empty,
		}},
	}
	update, values, err := buildUpdate(cr)
	if err != nil {
		t.Fatalf("buildUpdate() error: %v", err)
	}
	for name, raw := range map[string]json.RawMessage{
		"energy_sources": update.EnergySources, "device_consumption": update.DeviceConsumption,
		"device_consumption_water": update.DeviceConsumptionWater, "device_consumption_gas": update.DeviceConsumptionGas,
	} {
		if string(raw) != "[]" {
			t.Errorf("%s = %q, want []", name, raw)
		}
		if v, ok := values[name]; !ok || len(v) != 0 {
			t.Errorf("values[%s] = %v (present=%v), want empty present slice", name, v, ok)
		}
	}
}
