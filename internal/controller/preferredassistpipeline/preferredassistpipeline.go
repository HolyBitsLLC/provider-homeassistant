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

package preferredassistpipeline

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
	errNotPreferred        = "managed resource is not a PreferredAssistPipeline custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"

	// ExternalName is the fixed external-name of the singleton preferred
	// pipeline resource.
	ExternalName = "preferred"
)

// SetupGated registers the PreferredAssistPipeline controller with safe-start
// gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup PreferredAssistPipeline controller"))
		}
	}, v1alpha1.PreferredAssistPipelineGroupVersionKind)
	return nil
}

// Setup wires the PreferredAssistPipeline controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.PreferredAssistPipelineGroupKind)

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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.PreferredAssistPipelineList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for PreferredAssistPipeline")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.PreferredAssistPipelineGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.PreferredAssistPipeline{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.PreferredAssistPipeline)
	if !ok {
		return nil, errors.New(errNotPreferred)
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

// PreferredClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type PreferredClient interface {
	ListAssistPipelines(ctx context.Context) ([]ha.AssistPipeline, string, error)
	SetPreferredAssistPipeline(ctx context.Context, id string) error
}

type external struct {
	client PreferredClient
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.PreferredAssistPipeline)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotPreferred)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create sets the preferred pipeline and external-name.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != ExternalName {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q is invalid for PreferredAssistPipeline; expected %q", extName, ExternalName)
	}

	pipelines, preferred, err := e.client.ListAssistPipelines(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe preferred Assist pipeline")
	}
	name := ""
	for _, p := range pipelines {
		if p.ID == preferred {
			name = p.Name
			break
		}
	}
	cr.Status.AtProvider.PipelineID = preferred
	cr.Status.AtProvider.Name = name
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: preferred == cr.Spec.ForProvider.PipelineID,
	}, nil
}

func (e *external) apply(ctx context.Context, cr *v1alpha1.PreferredAssistPipeline) error {
	pipelineID := cr.Spec.ForProvider.PipelineID
	if err := e.client.SetPreferredAssistPipeline(ctx, pipelineID); err != nil {
		return errors.Wrapf(err, "cannot make pipeline %q preferred", pipelineID)
	}
	cr.Status.AtProvider.PipelineID = pipelineID
	// Best effort: look up the pipeline name for status.
	if pipelines, _, err := e.client.ListAssistPipelines(ctx); err == nil {
		for _, p := range pipelines {
			if p.ID == pipelineID {
				cr.Status.AtProvider.Name = p.Name
				break
			}
		}
	}
	return nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.PreferredAssistPipeline)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotPreferred)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := e.apply(ctx, cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	meta.SetExternalName(cr, ExternalName)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.PreferredAssistPipeline)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotPreferred)
	}
	if err := e.apply(ctx, cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.PreferredAssistPipeline)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotPreferred)
	}
	// Forget only: deleting the resource deliberately leaves Home Assistant's
	// preferred pipeline unchanged.
	cr.Status.SetConditions(xpv1.Deleting())
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
