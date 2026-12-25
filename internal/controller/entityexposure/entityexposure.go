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

package entityexposure

import (
	"context"
	"slices"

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
	errNotEntityExposure   = "managed resource is not an EntityExposure custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

var knownAssistants = []string{
	ha.AssistantConversation,
	ha.AssistantGoogleAssistant,
	ha.AssistantAmazonAlexa,
}

// SetupGated registers the EntityExposure controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup EntityExposure controller"))
		}
	}, v1alpha1.EntityExposureGroupVersionKind)
	return nil
}

// Setup wires the EntityExposure controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.EntityExposureGroupKind)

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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.EntityExposureList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for EntityExposure")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.EntityExposureGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.EntityExposure{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.EntityExposure)
	if !ok {
		return nil, errors.New(errNotEntityExposure)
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

// ExposureClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type ExposureClient interface {
	ListExposedEntities(ctx context.Context) (map[string]map[string]bool, error)
	ExposeEntity(ctx context.Context, assistants, entityIDs []string, shouldExpose bool) error
}

type external struct {
	client ExposureClient
}

func validateAssistants(assistants []string) error {
	if len(assistants) == 0 {
		return errors.New("spec.forProvider.assistants must contain at least one assistant")
	}
	for _, a := range assistants {
		if !slices.Contains(knownAssistants, a) {
			return errors.Errorf("unsupported assistant %q; supported assistants are %v", a, knownAssistants)
		}
	}
	return nil
}

func observedExposed(exposed map[string]map[string]bool, entityID string) []string {
	settings := exposed[entityID]
	out := make([]string, 0, len(settings))
	for assistant, on := range settings {
		if on {
			out = append(out, assistant)
		}
	}
	slices.Sort(out)
	return out
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.EntityExposure)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotEntityExposure)
	}
	if err := validateAssistants(cr.Spec.ForProvider.Assistants); err != nil {
		return managed.ExternalObservation{}, err
	}

	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != cr.Spec.ForProvider.EntityID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal spec.forProvider.entityId %q; entityId is immutable", extName, cr.Spec.ForProvider.EntityID)
	}

	exposed, err := e.client.ListExposedEntities(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe entity exposure")
	}
	settings := exposed[cr.Spec.ForProvider.EntityID]

	upToDate := true
	for _, assistant := range cr.Spec.ForProvider.Assistants {
		if settings[assistant] != cr.Spec.ForProvider.Expose {
			upToDate = false
		}
	}

	cr.Status.AtProvider.EntityID = cr.Spec.ForProvider.EntityID
	cr.Status.AtProvider.ExposedAssistants = observedExposed(exposed, cr.Spec.ForProvider.EntityID)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: upToDate,
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.EntityExposure)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotEntityExposure)
	}
	if err := validateAssistants(cr.Spec.ForProvider.Assistants); err != nil {
		return managed.ExternalCreation{}, err
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := e.client.ExposeEntity(ctx, cr.Spec.ForProvider.Assistants, []string{cr.Spec.ForProvider.EntityID}, cr.Spec.ForProvider.Expose); err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot set entity exposure")
	}
	meta.SetExternalName(cr, cr.Spec.ForProvider.EntityID)
	cr.Status.AtProvider.EntityID = cr.Spec.ForProvider.EntityID
	if cr.Spec.ForProvider.Expose {
		cr.Status.AtProvider.ExposedAssistants = ha.SortedStrings(cr.Spec.ForProvider.Assistants)
	} else {
		cr.Status.AtProvider.ExposedAssistants = nil
	}
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.EntityExposure)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotEntityExposure)
	}
	if err := validateAssistants(cr.Spec.ForProvider.Assistants); err != nil {
		return managed.ExternalUpdate{}, err
	}
	if err := e.client.ExposeEntity(ctx, cr.Spec.ForProvider.Assistants, []string{cr.Spec.ForProvider.EntityID}, cr.Spec.ForProvider.Expose); err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot set entity exposure")
	}
	cr.Status.AtProvider.EntityID = cr.Spec.ForProvider.EntityID
	// Keep the observed truthy list conservative; the next Observe refreshes it.
	obs := make(map[string]map[string]bool, 1)
	obs[cr.Spec.ForProvider.EntityID] = map[string]bool{}
	for _, a := range cr.Status.AtProvider.ExposedAssistants {
		obs[cr.Spec.ForProvider.EntityID][a] = true
	}
	for _, a := range cr.Spec.ForProvider.Assistants {
		if cr.Spec.ForProvider.Expose {
			obs[cr.Spec.ForProvider.EntityID][a] = true
		} else {
			delete(obs[cr.Spec.ForProvider.EntityID], a)
		}
	}
	cr.Status.AtProvider.ExposedAssistants = observedExposed(obs, cr.Spec.ForProvider.EntityID)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.EntityExposure)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotEntityExposure)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	if meta.GetExternalName(cr) == "" {
		return managed.ExternalDelete{}, nil
	}

	// Best effort: if this resource ever exposed the entity, withdraw exposure
	// for the assistants it manages. Never touch assistants outside the spec.
	needsCleanup := cr.Spec.ForProvider.Expose
	for _, a := range cr.Status.AtProvider.ExposedAssistants {
		if slices.Contains(cr.Spec.ForProvider.Assistants, a) {
			needsCleanup = true
			break
		}
	}
	if needsCleanup {
		_ = e.client.ExposeEntity(ctx, cr.Spec.ForProvider.Assistants, []string{cr.Spec.ForProvider.EntityID}, false)
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
