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

package exposenewentities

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
	errNotExposeNewEntities = "managed resource is not an ExposeNewEntities custom resource"
	errTrackPCUsage         = "cannot track ProviderConfig usage"
	errNewClient            = "cannot create Home Assistant client"
	errNoProviderConfigRef  = "providerConfigRef is required"
)

var knownAssistants = []string{
	ha.AssistantConversation,
	ha.AssistantGoogleAssistant,
	ha.AssistantAmazonAlexa,
}

// SetupGated registers the ExposeNewEntities controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup ExposeNewEntities controller"))
		}
	}, v1alpha1.ExposeNewEntitiesGroupVersionKind)
	return nil
}

// Setup wires the ExposeNewEntities controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.ExposeNewEntitiesGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is spec.forProvider.assistant, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.ExposeNewEntitiesList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for ExposeNewEntities")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.ExposeNewEntitiesGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.ExposeNewEntities{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.ExposeNewEntities)
	if !ok {
		return nil, errors.New(errNotExposeNewEntities)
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

// ExposeNewEntitiesClient is the subset of the Home Assistant client used by
// this controller. *ha.Client satisfies it.
type ExposeNewEntitiesClient interface {
	GetExposeNewEntities(ctx context.Context, assistant string) (bool, error)
	SetExposeNewEntities(ctx context.Context, assistant string, exposeNew bool) error
}

type external struct {
	client ExposeNewEntitiesClient
}

func validateAssistant(assistant string) error {
	if !slices.Contains(knownAssistants, assistant) {
		return errors.Errorf("unsupported assistant %q; supported assistants are %v", assistant, knownAssistants)
	}
	return nil
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.ExposeNewEntities)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotExposeNewEntities)
	}
	if meta.WasDeleted(cr) {
		// Delete leaves the singleton setting unchanged.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	assistant := cr.Spec.ForProvider.Assistant
	if err := validateAssistant(assistant); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != assistant {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal spec.forProvider.assistant %q; assistant is immutable", extName, assistant)
	}

	exposeNew, err := e.client.GetExposeNewEntities(ctx, assistant)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe expose-new-entities setting")
	}
	cr.Status.AtProvider.Assistant = assistant
	cr.Status.AtProvider.ExposeNew = exposeNew
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: exposeNew == cr.Spec.ForProvider.ExposeNew,
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.ExposeNewEntities)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotExposeNewEntities)
	}
	cr.Status.SetConditions(xpv1.Creating())
	assistant := cr.Spec.ForProvider.Assistant
	if err := validateAssistant(assistant); err != nil {
		return managed.ExternalCreation{}, err
	}
	if err := e.client.SetExposeNewEntities(ctx, assistant, cr.Spec.ForProvider.ExposeNew); err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot set expose-new-entities setting")
	}
	meta.SetExternalName(cr, assistant)
	cr.Status.AtProvider.Assistant = assistant
	cr.Status.AtProvider.ExposeNew = cr.Spec.ForProvider.ExposeNew
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.ExposeNewEntities)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotExposeNewEntities)
	}
	assistant := cr.Spec.ForProvider.Assistant
	if err := validateAssistant(assistant); err != nil {
		return managed.ExternalUpdate{}, err
	}
	if meta.GetExternalName(cr) == "" {
		return managed.ExternalUpdate{}, errors.New("ExposeNewEntities has no external-name")
	}
	if err := e.client.SetExposeNewEntities(ctx, assistant, cr.Spec.ForProvider.ExposeNew); err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot set expose-new-entities setting")
	}
	cr.Status.AtProvider.Assistant = assistant
	cr.Status.AtProvider.ExposeNew = cr.Spec.ForProvider.ExposeNew
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.ExposeNewEntities)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotExposeNewEntities)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	// Singleton setting: deletion forgets the resource and leaves Home
	// Assistant's expose-new-entities setting unchanged.
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
