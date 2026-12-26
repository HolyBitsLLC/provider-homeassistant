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

package floor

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
	errNotFloor            = "managed resource is not a Floor custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the Floor controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Floor controller"))
		}
	}, v1alpha1.FloorGroupVersionKind)
	return nil
}

// Setup wires the Floor controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.FloorGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated floor_id, set on Create.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.FloorList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Floor")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.FloorGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Floor{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Floor)
	if !ok {
		return nil, errors.New(errNotFloor)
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

// FloorClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type FloorClient interface {
	ListFloors(ctx context.Context) ([]ha.FloorEntry, error)
	CreateFloor(ctx context.Context, fields ha.FloorFields) (*ha.FloorEntry, error)
	UpdateFloor(ctx context.Context, floorID string, fields ha.FloorFields) (*ha.FloorEntry, error)
	DeleteFloor(ctx context.Context, floorID string) error
}

type external struct {
	client FloorClient
}

func desiredFields(cr *v1alpha1.Floor) ha.FloorFields {
	p := cr.Spec.ForProvider
	return ha.FloorFields{Name: p.Name, Aliases: p.Aliases, Icon: p.Icon, Level: p.Level}
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func sameOptString(a, b *string) bool {
	return ha.StringPtrValue(a, "") == ha.StringPtrValue(b, "")
}

func intPtrEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func floorMatches(f *ha.FloorEntry, fields ha.FloorFields) bool {
	return f.Name == fields.Name &&
		ha.StringSetEqual(f.Aliases, fields.Aliases) &&
		sameOptString(f.Icon, fields.Icon) &&
		intPtrEqual(f.Level, fields.Level)
}

func setObservation(cr *v1alpha1.Floor, f *ha.FloorEntry) {
	cr.Status.AtProvider = v1alpha1.FloorObservation{
		FloorID: f.FloorID,
		Name:    f.Name,
		Aliases: append([]string(nil), f.Aliases...),
		Icon:    copyStringPtr(f.Icon),
		Level:   copyIntPtr(f.Level),
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Floor)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotFloor)
	}
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.name is required")
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	floors, err := e.client.ListFloors(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe floors")
	}
	for i := range floors {
		if floors[i].FloorID != extName {
			continue
		}
		setObservation(cr, &floors[i])
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: floorMatches(&floors[i], desiredFields(cr)),
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Floor)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotFloor)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return managed.ExternalCreation{}, errors.New("spec.forProvider.name is required")
	}
	f, err := e.client.CreateFloor(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create floor")
	}
	if f == nil || f.FloorID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create floor: Home Assistant returned no floor_id")
	}
	meta.SetExternalName(cr, f.FloorID)
	if f.Name == "" {
		f.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, f)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Floor)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotFloor)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Floor has no external-name")
	}
	f, err := e.client.UpdateFloor(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update floor")
	}
	if f == nil || f.FloorID == "" {
		fields := desiredFields(cr)
		f = &ha.FloorEntry{
			FloorID: extName, Name: fields.Name, Aliases: fields.Aliases,
			Icon: fields.Icon, Level: fields.Level,
		}
	}
	setObservation(cr, f)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Floor)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotFloor)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteFloor(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete floor")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
