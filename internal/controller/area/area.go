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

package area

import (
	"context"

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
	errNotArea             = "managed resource is not an Area custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the Area controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Area controller"))
		}
	}, v1alpha1.AreaGroupVersionKind)
	return nil
}

// Setup wires the Area controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.AreaGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.AreaList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Area")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.AreaGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Area{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Area)
	if !ok {
		return nil, errors.New(errNotArea)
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

// AreaClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type AreaClient interface {
	ListAreas(ctx context.Context) ([]ha.Area, error)
	CreateArea(ctx context.Context, fields ha.AreaFields) (*ha.Area, error)
	UpdateArea(ctx context.Context, areaID string, fields ha.AreaFields) (*ha.Area, error)
	DeleteArea(ctx context.Context, areaID string) error
}

type external struct {
	client AreaClient
}

func desiredFields(cr *v1alpha1.Area) ha.AreaFields {
	p := cr.Spec.ForProvider
	return ha.AreaFields{
		Name:                p.Name,
		Aliases:             p.Aliases,
		FloorID:             p.FloorID,
		Icon:                p.Icon,
		Labels:              p.Labels,
		Picture:             p.Picture,
		TemperatureEntityID: p.TemperatureEntityID,
		HumidityEntityID:    p.HumidityEntityID,
	}
}

func sameOptString(a, b *string) bool {
	return ha.StringPtrValue(a, "") == ha.StringPtrValue(b, "")
}

func areaMatches(a *ha.Area, f ha.AreaFields) bool {
	return a.Name == f.Name &&
		ha.StringSetEqual(a.Aliases, f.Aliases) &&
		ha.StringSetEqual(a.Labels, f.Labels) &&
		sameOptString(a.FloorID, f.FloorID) &&
		sameOptString(a.Icon, f.Icon) &&
		sameOptString(a.Picture, f.Picture) &&
		sameOptString(a.TemperatureEntityID, f.TemperatureEntityID) &&
		sameOptString(a.HumidityEntityID, f.HumidityEntityID)
}

func setObservation(cr *v1alpha1.Area, a *ha.Area) {
	cr.Status.AtProvider = v1alpha1.AreaObservation{
		AreaID:              a.AreaID,
		Name:                a.Name,
		Aliases:             a.Aliases,
		FloorID:             a.FloorID,
		Icon:                a.Icon,
		Labels:              a.Labels,
		Picture:             a.Picture,
		TemperatureEntityID: a.TemperatureEntityID,
		HumidityEntityID:    a.HumidityEntityID,
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Area)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotArea)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	areas, err := e.client.ListAreas(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe areas")
	}
	for i := range areas {
		if areas[i].AreaID != extName {
			continue
		}
		setObservation(cr, &areas[i])
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: areaMatches(&areas[i], desiredFields(cr)),
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Area)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotArea)
	}
	cr.Status.SetConditions(xpv1.Creating())
	a, err := e.client.CreateArea(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create area")
	}
	meta.SetExternalName(cr, a.AreaID)
	if a.Name == "" {
		a.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, a)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Area)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotArea)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Area has no external-name")
	}
	a, err := e.client.UpdateArea(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update area")
	}
	if a == nil || a.AreaID == "" {
		f := desiredFields(cr)
		a = &ha.Area{
			AreaID:              extName,
			Name:                f.Name,
			Aliases:             f.Aliases,
			FloorID:             f.FloorID,
			Icon:                f.Icon,
			Labels:              f.Labels,
			Picture:             f.Picture,
			TemperatureEntityID: f.TemperatureEntityID,
			HumidityEntityID:    f.HumidityEntityID,
		}
	}
	setObservation(cr, a)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Area)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotArea)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteArea(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete area")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
