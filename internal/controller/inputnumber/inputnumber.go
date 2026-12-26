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

package inputnumber

import (
	"context"
	"strings"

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
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/providerconfig"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

const (
	errNotInputNumber      = "managed resource is not an InputNumber custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the InputNumber controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup InputNumber controller"))
		}
	}, v1alpha1.InputNumberGroupVersionKind)
	return nil
}

// Setup wires the InputNumber controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.InputNumberGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated input_number_id, set
		// on Create; it is never defaulted to metadata.name.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.InputNumberList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for InputNumber")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.InputNumberGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.InputNumber{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.InputNumber)
	if !ok {
		return nil, errors.New(errNotInputNumber)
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

// InputNumberClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type InputNumberClient interface {
	ListInputNumbers(ctx context.Context) ([]ha.InputNumberEntry, error)
	CreateInputNumber(ctx context.Context, fields ha.InputNumberFields) (*ha.InputNumberEntry, error)
	UpdateInputNumber(ctx context.Context, id string, fields ha.InputNumberFields) (*ha.InputNumberEntry, error)
	DeleteInputNumber(ctx context.Context, id string) error
}

type external struct {
	client InputNumberClient
}

func desiredFields(cr *v1alpha1.InputNumber) ha.InputNumberFields {
	p := cr.Spec.ForProvider
	return ha.InputNumberFields{
		Name: p.Name, Min: p.Min, Max: p.Max, Initial: p.Initial, Step: p.Step,
		Icon: p.Icon, UnitOfMeasurement: p.UnitOfMeasurement, DeviceClass: p.DeviceClass, Mode: p.Mode,
	}
}

func validate(cr *v1alpha1.InputNumber) error {
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("spec.forProvider.name is required")
	}
	if p.Min >= p.Max {
		return errors.New("spec.forProvider.min must be less than spec.forProvider.max")
	}
	if p.Initial != nil && (*p.Initial < p.Min || *p.Initial > p.Max) {
		return errors.New("spec.forProvider.initial must be within min and max")
	}
	if p.Step != nil && *p.Step <= 0 {
		return errors.New("spec.forProvider.step must be greater than 0")
	}
	if p.Mode != nil && *p.Mode != "box" && *p.Mode != "slider" {
		return errors.New("spec.forProvider.mode must be box or slider")
	}
	return nil
}

func floatValue(p *float64, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	return *p
}

func strValue(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}

func sameOptFloat(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func matches(e *ha.InputNumberEntry, f ha.InputNumberFields) bool {
	return e.Name == f.Name &&
		e.Min == f.Min && e.Max == f.Max &&
		sameOptFloat(e.Initial, f.Initial) &&
		e.Step == floatValue(f.Step, 1) &&
		ha.StringPtrEqual(e.Icon, f.Icon) &&
		ha.StringPtrEqual(e.UnitOfMeasurement, f.UnitOfMeasurement) &&
		ha.StringPtrEqual(e.DeviceClass, f.DeviceClass) &&
		e.Mode == strValue(f.Mode, "slider")
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyFloatPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func setObservation(cr *v1alpha1.InputNumber, e *ha.InputNumberEntry) {
	cr.Status.AtProvider = v1alpha1.InputNumberObservation{
		ID:                e.ID,
		Name:              e.Name,
		Min:               e.Min,
		Max:               e.Max,
		Initial:           copyFloatPtr(e.Initial),
		Step:              e.Step,
		Icon:              copyStringPtr(e.Icon),
		UnitOfMeasurement: copyStringPtr(e.UnitOfMeasurement),
		DeviceClass:       copyStringPtr(e.DeviceClass),
		Mode:              e.Mode,
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.InputNumber)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotInputNumber)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	entries, err := e.client.ListInputNumbers(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe input_number helpers")
	}
	for i := range entries {
		if entries[i].ID != extName {
			continue
		}
		setObservation(cr, &entries[i])
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: matches(&entries[i], desiredFields(cr)),
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.InputNumber)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotInputNumber)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := validate(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	entry, err := e.client.CreateInputNumber(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create input_number helper")
	}
	if entry == nil || entry.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create input_number helper: Home Assistant returned no id")
	}
	meta.SetExternalName(cr, entry.ID)
	if entry.Name == "" {
		entry.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.InputNumber)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotInputNumber)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("InputNumber has no external-name")
	}
	entry, err := e.client.UpdateInputNumber(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update input_number helper")
	}
	if entry == nil || entry.ID == "" {
		f := desiredFields(cr)
		entry = &ha.InputNumberEntry{
			ID: extName, Name: f.Name, Min: f.Min, Max: f.Max, Initial: copyFloatPtr(f.Initial),
			Step: floatValue(f.Step, 1), Icon: copyStringPtr(f.Icon),
			UnitOfMeasurement: copyStringPtr(f.UnitOfMeasurement), DeviceClass: copyStringPtr(f.DeviceClass),
			Mode: strValue(f.Mode, "slider"),
		}
	}
	setObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.InputNumber)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotInputNumber)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteInputNumber(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete input_number helper")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
