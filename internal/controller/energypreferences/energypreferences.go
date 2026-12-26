/*
Copyright 2025 The HolyBitsLLC Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package energypreferences

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/ratelimiter"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/statemetrics"
	"github.com/pkg/errors"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/providerconfig"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

const (
	errNotEnergyPreferences = "managed resource is not an EnergyPreferences custom resource"
	errTrackPCUsage         = "cannot track ProviderConfig usage"
	errNewClient            = "cannot create Home Assistant client"
	errNoProviderConfigRef  = "providerConfigRef is required"

	// ExternalName is the fixed external-name of the singleton energy
	// preferences resource.
	ExternalName = "default"
)

// SetupGated registers the EnergyPreferences controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup EnergyPreferences controller"))
		}
	}, v1alpha1.EnergyPreferencesGroupVersionKind)
	return nil
}

// Setup wires the EnergyPreferences controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.EnergyPreferencesGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the fixed singleton external-name "default".
		managed.WithInitializers(),
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithPollInterval(o.PollInterval),
		managed.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))),
	}

	if o.Features.Enabled(feature.EnableBetaManagementPolicies) {
		opts = append(opts, managed.WithManagementPolicies())
	}
	if o.Features.Enabled(feature.EnableAlphaChangeLogs) {
		opts = append(opts, managed.WithChangeLogger(o.ChangeLogOptions.ChangeLogger))
	}
	if o.MetricOptions != nil {
		opts = append(opts, managed.WithMetricRecorder(o.MetricOptions.MRMetrics))
	}
	if o.MetricOptions != nil && o.MetricOptions.MRStateMetrics != nil {
		stateMetricsRecorder := statemetrics.NewMRStateRecorder(
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.EnergyPreferencesList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for EnergyPreferences")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.EnergyPreferencesGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.EnergyPreferences{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.EnergyPreferences)
	if !ok {
		return nil, errors.New(errNotEnergyPreferences)
	}
	if err := c.usage.Track(ctx, cr); err != nil {
		return nil, errors.Wrap(err, errTrackPCUsage)
	}
	ref := cr.GetProviderConfigReference()
	if ref == nil {
		return nil, errors.New(errNoProviderConfigRef)
	}
	cl, err := providerconfig.NewClient(ctx, c.kube, ref, cr.GetNamespace())
	if err != nil {
		return nil, errors.Wrap(err, errNewClient)
	}
	return &external{client: cl}, nil
}

// EnergyPreferencesClient is the subset of the Home Assistant client used by
// this controller. *ha.Client satisfies it.
type EnergyPreferencesClient interface {
	GetEnergyPreferences(ctx context.Context) (ha.EnergyPreferences, error)
	SaveEnergyPreferences(ctx context.Context, update ha.EnergyPreferencesUpdate) (ha.EnergyPreferences, error)
}

type external struct {
	client EnergyPreferencesClient
}

type listField struct {
	fieldName string // spec.forProvider field name for errors
	prefKey   string // energy prefs key / save_prefs field
	sources   bool   // apply energy_sources normalization
	list      *[]apiextensionsv1.JSON
}

func fieldsOf(cr *v1alpha1.EnergyPreferences) []listField {
	p := cr.Spec.ForProvider
	return []listField{
		{fieldName: "energySources", prefKey: "energy_sources", sources: true, list: p.EnergySources},
		{fieldName: "deviceConsumption", prefKey: "device_consumption", list: p.DeviceConsumption},
		{fieldName: "deviceConsumptionWater", prefKey: "device_consumption_water", list: p.DeviceConsumptionWater},
		{fieldName: "deviceConsumptionGas", prefKey: "device_consumption_gas", list: p.DeviceConsumptionGas},
	}
}

// decodeDesiredList validates that every element is a JSON object and returns
// the raw JSON array bytes and decoded values. present is false when the field
// is omitted (nil pointer), so Home Assistant leaves it untouched.
func decodeDesiredList(f listField) (raw json.RawMessage, values []any, present bool, err error) {
	if f.list == nil {
		return nil, nil, false, nil
	}
	values = make([]any, 0, len(*f.list))
	for i := range *f.list {
		objRaw := (*f.list)[i].Raw
		if _, err := ha.DecodeJSONObject(objRaw); err != nil {
			return nil, nil, false, errors.Errorf("spec.forProvider.%s[%d] must be a JSON object", f.fieldName, i)
		}
		var v any
		if err := json.Unmarshal(objRaw, &v); err != nil {
			return nil, nil, false, errors.Errorf("spec.forProvider.%s[%d] must be valid JSON", f.fieldName, i)
		}
		values = append(values, v)
	}
	if len(*f.list) == 0 {
		raw = json.RawMessage("[]")
		return raw, values, true, nil
	}
	raw, err = json.Marshal(*f.list)
	if err != nil {
		return nil, nil, false, errors.Wrapf(err, "cannot encode spec.forProvider.%s", f.fieldName)
	}
	return raw, values, true, nil
}

// normalizeDropNulls removes map entries whose value is null (Home Assistant's
// energy schemas materialize many omitted optional fields as explicit nulls).
func normalizeDropNulls(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, child := range x {
			nv := normalizeDropNulls(child)
			if nv == nil {
				continue
			}
			out[k] = nv
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = normalizeDropNulls(x[i])
		}
		return out
	default:
		return v
	}
}

// normalizeSources applies normalizeDropNulls and ignores the top-level
// stat_rate Home Assistant derives/overwrites when a battery or grid source has
// a power_config.
func normalizeSources(values []any) []any {
	out := make([]any, len(values))
	for i, item := range values {
		norm := normalizeDropNulls(item)
		if m, ok := norm.(map[string]any); ok {
			if _, hasPowerConfig := m["power_config"]; hasPowerConfig {
				delete(m, "stat_rate")
			}
		}
		out[i] = norm
	}
	return out
}

func normalizeList(values []any, sources bool) []any {
	if values == nil {
		values = []any{}
	}
	if sources {
		return normalizeSources(values)
	}
	norm, _ := normalizeDropNulls(values).([]any)
	return norm
}

func decodeObservedList(prefs ha.EnergyPreferences, f listField) ([]any, error) {
	raw, ok := prefs[f.prefKey]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return []any{}, nil
	}
	var values []any
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, errors.Errorf("observed %s is not a JSON array: %v", f.prefKey, err)
	}
	return values, nil
}

func listsEqual(desired, observed []any, sources bool) bool {
	return ha.ValuesEqual(normalizeList(desired, sources), normalizeList(observed, sources))
}

func countRawArray(raw json.RawMessage) int {
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return 0
	}
	return len(arr)
}

func preferencesHash(prefs ha.EnergyPreferences) string {
	if len(prefs) == 0 {
		return ""
	}
	decoded := make(map[string]any, len(prefs))
	for k, raw := range prefs {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return ""
		}
		decoded[k] = v
	}
	b, err := json.Marshal(decoded)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func fillObservation(cr *v1alpha1.EnergyPreferences, prefs ha.EnergyPreferences) {
	cr.Status.AtProvider = v1alpha1.EnergyPreferencesObservation{
		PreferencesHash:             preferencesHash(prefs),
		EnergySourcesCount:          countRawArray(prefs["energy_sources"]),
		DeviceConsumptionCount:      countRawArray(prefs["device_consumption"]),
		DeviceConsumptionWaterCount: countRawArray(prefs["device_consumption_water"]),
		DeviceConsumptionGasCount:   countRawArray(prefs["device_consumption_gas"]),
	}
}

func buildUpdate(cr *v1alpha1.EnergyPreferences) (ha.EnergyPreferencesUpdate, map[string][]any, error) {
	var update ha.EnergyPreferencesUpdate
	desiredValues := map[string][]any{}
	for _, f := range fieldsOf(cr) {
		raw, values, present, err := decodeDesiredList(f)
		if err != nil {
			return update, nil, err
		}
		if !present {
			continue
		}
		desiredValues[f.prefKey] = values
		switch f.prefKey {
		case "energy_sources":
			update.EnergySources = raw
		case "device_consumption":
			update.DeviceConsumption = raw
		case "device_consumption_water":
			update.DeviceConsumptionWater = raw
		case "device_consumption_gas":
			update.DeviceConsumptionGas = raw
		}
	}
	return update, desiredValues, nil
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.EnergyPreferences)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotEnergyPreferences)
	}
	_, desiredValues, err := buildUpdate(cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create applies present fields and sets external-name.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != ExternalName {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q is invalid for EnergyPreferences; expected %q", extName, ExternalName)
	}

	prefs, err := e.client.GetEnergyPreferences(ctx)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			// No preferences saved yet: Create initializes them.
			return managed.ExternalObservation{ResourceExists: false}, nil
		}
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe energy preferences")
	}

	drift := false
	for _, f := range fieldsOf(cr) {
		desired, managedField := desiredValues[f.prefKey]
		if !managedField {
			continue
		}
		observed, err := decodeObservedList(prefs, f)
		if err != nil {
			return managed.ExternalObservation{}, err
		}
		if !listsEqual(desired, observed, f.sources) {
			drift = true
		}
	}
	fillObservation(cr, prefs)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: !drift,
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.EnergyPreferences)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotEnergyPreferences)
	}
	update, _, err := buildUpdate(cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	cr.Status.SetConditions(xpv1.Creating())
	prefs, err := e.client.SaveEnergyPreferences(ctx, update)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot initialize energy preferences")
	}
	meta.SetExternalName(cr, ExternalName)
	fillObservation(cr, prefs)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.EnergyPreferences)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotEnergyPreferences)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("EnergyPreferences has no external-name")
	}
	if extName != ExternalName {
		return managed.ExternalUpdate{}, errors.Errorf("external-name %q is invalid for EnergyPreferences; expected %q", extName, ExternalName)
	}
	update, _, err := buildUpdate(cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	prefs, err := e.client.SaveEnergyPreferences(ctx, update)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot save energy preferences")
	}
	fillObservation(cr, prefs)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.EnergyPreferences)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotEnergyPreferences)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	// Forget only: energy preferences are a singleton and are deliberately left
	// unchanged in Home Assistant when this resource is deleted.
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
