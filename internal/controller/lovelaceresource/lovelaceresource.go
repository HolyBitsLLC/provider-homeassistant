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

package lovelaceresource

import (
	"context"
	"slices"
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
	errNotLovelaceResource = "managed resource is not a LovelaceResource custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

var validResourceTypes = []string{
	ha.LovelaceResourceTypeJS,
	ha.LovelaceResourceTypeCSS,
	ha.LovelaceResourceTypeModule,
	ha.LovelaceResourceTypeHTML,
}

// SetupGated registers the LovelaceResource controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup LovelaceResource controller"))
		}
	}, v1alpha1.LovelaceResourceGroupVersionKind)
	return nil
}

// Setup wires the LovelaceResource controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.LovelaceResourceGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated resource id, set on Create or adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.LovelaceResourceList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for LovelaceResource")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.LovelaceResourceGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.LovelaceResource{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.LovelaceResource)
	if !ok {
		return nil, errors.New(errNotLovelaceResource)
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

// LovelaceResourceClient is the subset of the Home Assistant client used by
// this controller. *ha.Client satisfies it.
type LovelaceResourceClient interface {
	GetLovelaceInfo(ctx context.Context) (string, error)
	ListLovelaceResources(ctx context.Context) ([]ha.LovelaceResourceEntry, error)
	CreateLovelaceResource(ctx context.Context, fields ha.LovelaceResourceFields) (*ha.LovelaceResourceEntry, error)
	UpdateLovelaceResource(ctx context.Context, resourceID string, fields ha.LovelaceResourceFields) (*ha.LovelaceResourceEntry, error)
	DeleteLovelaceResource(ctx context.Context, resourceID string) error
}

type external struct {
	client LovelaceResourceClient
}

func validateSpec(cr *v1alpha1.LovelaceResource) error {
	if strings.TrimSpace(cr.Spec.ForProvider.URL) == "" {
		return errors.New("spec.forProvider.url is required")
	}
	if !slices.Contains(validResourceTypes, cr.Spec.ForProvider.ResType) {
		return errors.Errorf("unsupported spec.forProvider.resType %q; supported types are %v", cr.Spec.ForProvider.ResType, validResourceTypes)
	}
	return nil
}

func desiredFields(cr *v1alpha1.LovelaceResource) ha.LovelaceResourceFields {
	return ha.LovelaceResourceFields{URL: cr.Spec.ForProvider.URL, ResType: cr.Spec.ForProvider.ResType}
}

func ensureStorageMode(ctx context.Context, c LovelaceResourceClient) error {
	mode, err := c.GetLovelaceInfo(ctx)
	if err != nil {
		return errors.Wrap(err, "cannot determine Home Assistant lovelace resource_mode")
	}
	if mode != ha.LovelaceModeStorage {
		return errors.Errorf("Lovelace resources are only manageable when lovelace resource_mode is %q (Home Assistant reports %q); YAML-mode resources are read-only and out of scope", ha.LovelaceModeStorage, mode)
	}
	return nil
}

func fillObservation(cr *v1alpha1.LovelaceResource, entry *ha.LovelaceResourceEntry, fallback ha.LovelaceResourceFields) {
	if entry == nil {
		entry = &ha.LovelaceResourceEntry{}
	}
	obs := v1alpha1.LovelaceResourceObservation{
		ID:      entry.ID,
		URL:     entry.URL,
		ResType: entry.Type,
	}
	if obs.ID == "" {
		obs.ID = meta.GetExternalName(cr)
	}
	if obs.URL == "" {
		obs.URL = fallback.URL
	}
	if obs.ResType == "" {
		obs.ResType = fallback.ResType
	}
	cr.Status.AtProvider = obs
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.LovelaceResource)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotLovelaceResource)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	if err := ensureStorageMode(ctx, e.client); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create adopts a matching URL+type or creates one.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	resources, err := e.client.ListLovelaceResources(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe lovelace resources")
	}
	for i := range resources {
		if resources[i].ID != extName {
			continue
		}
		entry := &resources[i]
		fillObservation(cr, entry, desiredFields(cr))
		cr.Status.SetConditions(xpv1.Available())
		drift := entry.URL != cr.Spec.ForProvider.URL || entry.Type != cr.Spec.ForProvider.ResType
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: !drift,
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.LovelaceResource)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotLovelaceResource)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	if err := ensureStorageMode(ctx, e.client); err != nil {
		return managed.ExternalCreation{}, err
	}
	cr.Status.SetConditions(xpv1.Creating())
	fields := desiredFields(cr)

	// Adoption lookup is only performed when no external-name is set. If an
	// explicit external-name was supplied and its resource is missing in Home
	// Assistant, Create creates a replacement with a new id.
	if meta.GetExternalName(cr) == "" {
		resources, err := e.client.ListLovelaceResources(ctx)
		if err != nil {
			return managed.ExternalCreation{}, errors.Wrap(err, "cannot list lovelace resources before create")
		}
		for i := range resources {
			if resources[i].URL != fields.URL {
				continue
			}
			if resources[i].Type != fields.ResType {
				return managed.ExternalCreation{}, errors.Errorf("a Lovelace resource with url %q already exists with resType %q (id %s); refusing to create a duplicate with resType %q", fields.URL, resources[i].Type, resources[i].ID, fields.ResType)
			}
			// Adopt an existing exact URL+type match instead of creating a duplicate.
			entry := resources[i]
			meta.SetExternalName(cr, entry.ID)
			fillObservation(cr, &entry, fields)
			return managed.ExternalCreation{}, nil
		}
	}

	created, err := e.client.CreateLovelaceResource(ctx, fields)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create lovelace resource")
	}
	if created == nil || created.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create lovelace resource: Home Assistant returned no resource_id")
	}
	meta.SetExternalName(cr, created.ID)
	fillObservation(cr, created, fields)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.LovelaceResource)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotLovelaceResource)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	if err := ensureStorageMode(ctx, e.client); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("LovelaceResource has no external-name")
	}
	fields := desiredFields(cr)
	updated, err := e.client.UpdateLovelaceResource(ctx, extName, fields)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update lovelace resource")
	}
	if updated == nil {
		updated = &ha.LovelaceResourceEntry{}
	}
	updated.ID = extName
	fillObservation(cr, updated, fields)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.LovelaceResource)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotLovelaceResource)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	mode, err := e.client.GetLovelaceInfo(ctx)
	if err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot determine Home Assistant lovelace resource_mode")
	}
	if mode != ha.LovelaceModeStorage {
		// Never mutate YAML-mode resources; forget the resource without
		// touching Home Assistant configuration.
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteLovelaceResource(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete lovelace resource")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
