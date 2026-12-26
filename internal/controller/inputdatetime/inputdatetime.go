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

package inputdatetime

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
	errNotInputDatetime    = "managed resource is not an InputDatetime custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the InputDatetime controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup InputDatetime controller"))
		}
	}, v1alpha1.InputDatetimeGroupVersionKind)
	return nil
}

// Setup wires the InputDatetime controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.InputDatetimeGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated input_datetime_id, set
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.InputDatetimeList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for InputDatetime")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.InputDatetimeGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.InputDatetime{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.InputDatetime)
	if !ok {
		return nil, errors.New(errNotInputDatetime)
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

// InputDatetimeClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type InputDatetimeClient interface {
	ListInputDatetimes(ctx context.Context) ([]ha.InputDatetimeEntry, error)
	CreateInputDatetime(ctx context.Context, fields ha.InputDatetimeFields) (*ha.InputDatetimeEntry, error)
	UpdateInputDatetime(ctx context.Context, id string, fields ha.InputDatetimeFields) (*ha.InputDatetimeEntry, error)
	DeleteInputDatetime(ctx context.Context, id string) error
}

type external struct {
	client InputDatetimeClient
}

func desiredFields(cr *v1alpha1.InputDatetime) ha.InputDatetimeFields {
	p := cr.Spec.ForProvider
	return ha.InputDatetimeFields{Name: p.Name, HasDate: p.HasDate, HasTime: p.HasTime, Icon: p.Icon, Initial: p.Initial}
}

func boolValue(p *bool, fallback bool) bool {
	if p == nil {
		return fallback
	}
	return *p
}

func validate(cr *v1alpha1.InputDatetime) error {
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("spec.forProvider.name is required")
	}
	if !boolValue(p.HasDate, false) && !boolValue(p.HasTime, false) {
		return errors.New("at least one of spec.forProvider.hasDate or spec.forProvider.hasTime must be true")
	}
	return nil
}

func matches(e *ha.InputDatetimeEntry, f ha.InputDatetimeFields) bool {
	return e.Name == f.Name &&
		e.HasDate == boolValue(f.HasDate, false) &&
		e.HasTime == boolValue(f.HasTime, false) &&
		ha.StringPtrEqual(e.Icon, f.Icon) &&
		ha.StringPtrEqual(e.Initial, f.Initial)
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func setObservation(cr *v1alpha1.InputDatetime, e *ha.InputDatetimeEntry) {
	cr.Status.AtProvider = v1alpha1.InputDatetimeObservation{
		ID:      e.ID,
		Name:    e.Name,
		HasDate: e.HasDate,
		HasTime: e.HasTime,
		Icon:    copyStringPtr(e.Icon),
		Initial: copyStringPtr(e.Initial),
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.InputDatetime)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotInputDatetime)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	entries, err := e.client.ListInputDatetimes(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe input_datetime helpers")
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
	cr, ok := mg.(*v1alpha1.InputDatetime)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotInputDatetime)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := validate(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	entry, err := e.client.CreateInputDatetime(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create input_datetime helper")
	}
	if entry == nil || entry.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create input_datetime helper: Home Assistant returned no id")
	}
	meta.SetExternalName(cr, entry.ID)
	if entry.Name == "" {
		entry.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.InputDatetime)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotInputDatetime)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("InputDatetime has no external-name")
	}
	entry, err := e.client.UpdateInputDatetime(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update input_datetime helper")
	}
	if entry == nil || entry.ID == "" {
		f := desiredFields(cr)
		entry = &ha.InputDatetimeEntry{
			ID: extName, Name: f.Name, HasDate: boolValue(f.HasDate, false), HasTime: boolValue(f.HasTime, false),
			Icon: copyStringPtr(f.Icon), Initial: copyStringPtr(f.Initial),
		}
	}
	setObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.InputDatetime)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotInputDatetime)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteInputDatetime(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete input_datetime helper")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
