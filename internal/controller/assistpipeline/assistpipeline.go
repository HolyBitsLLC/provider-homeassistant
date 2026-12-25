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

package assistpipeline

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
	errNotAssistPipeline   = "managed resource is not an AssistPipeline custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the AssistPipeline controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup AssistPipeline controller"))
		}
	}, v1alpha1.AssistPipelineGroupVersionKind)
	return nil
}

// Setup wires the AssistPipeline controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.AssistPipelineGroupKind)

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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.AssistPipelineList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for AssistPipeline")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.AssistPipelineGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.AssistPipeline{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.AssistPipeline)
	if !ok {
		return nil, errors.New(errNotAssistPipeline)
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

// PipelineClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type PipelineClient interface {
	ListAssistPipelines(ctx context.Context) ([]ha.AssistPipeline, string, error)
	CreateAssistPipeline(ctx context.Context, fields ha.AssistPipelineFields) (*ha.AssistPipeline, error)
	UpdateAssistPipeline(ctx context.Context, id string, fields ha.AssistPipelineFields) (*ha.AssistPipeline, error)
	DeleteAssistPipeline(ctx context.Context, id string) error
}

type external struct {
	client PipelineClient
}

func desiredFields(cr *v1alpha1.AssistPipeline) ha.AssistPipelineFields {
	p := cr.Spec.ForProvider
	preferLocal := false
	if p.PreferLocalIntents != nil {
		preferLocal = *p.PreferLocalIntents
	}
	return ha.AssistPipelineFields{
		Name:                 p.Name,
		Language:             p.Language,
		ConversationEngine:   p.ConversationEngine,
		ConversationLanguage: p.ConversationLanguage,
		STTEngine:            p.STTEngine,
		STTLanguage:          p.STTLanguage,
		TTSEngine:            p.TTSEngine,
		TTSLanguage:          p.TTSLanguage,
		TTSVoice:             p.TTSVoice,
		WakeWordEntity:       p.WakeWordEntity,
		WakeWordID:           p.WakeWordID,
		PreferLocalIntents:   preferLocal,
	}
}

func pipelineMatches(p ha.AssistPipeline, f ha.AssistPipelineFields) bool {
	return p.Name == f.Name &&
		p.Language == f.Language &&
		p.ConversationEngine == f.ConversationEngine &&
		p.ConversationLanguage == f.ConversationLanguage &&
		ha.StringPtrEqual(p.STTEngine, f.STTEngine) &&
		ha.StringPtrEqual(p.STTLanguage, f.STTLanguage) &&
		ha.StringPtrEqual(p.TTSEngine, f.TTSEngine) &&
		ha.StringPtrEqual(p.TTSLanguage, f.TTSLanguage) &&
		ha.StringPtrEqual(p.TTSVoice, f.TTSVoice) &&
		ha.StringPtrEqual(p.WakeWordEntity, f.WakeWordEntity) &&
		ha.StringPtrEqual(p.WakeWordID, f.WakeWordID) &&
		p.PreferLocalIntents == f.PreferLocalIntents
}

func setObservation(cr *v1alpha1.AssistPipeline, p ha.AssistPipeline, preferred bool) {
	cr.Status.AtProvider = v1alpha1.AssistPipelineObservation{
		PipelineID:           p.ID,
		Preferred:            preferred,
		Name:                 p.Name,
		Language:             p.Language,
		ConversationEngine:   p.ConversationEngine,
		ConversationLanguage: p.ConversationLanguage,
		STTEngine:            p.STTEngine,
		STTLanguage:          p.STTLanguage,
		TTSEngine:            p.TTSEngine,
		TTSLanguage:          p.TTSLanguage,
		TTSVoice:             p.TTSVoice,
		WakeWordEntity:       p.WakeWordEntity,
		WakeWordID:           p.WakeWordID,
		PreferLocalIntents:   p.PreferLocalIntents,
	}
}

func setObservationFromSpec(cr *v1alpha1.AssistPipeline, id string, preferred bool) {
	f := desiredFields(cr)
	cr.Status.AtProvider = v1alpha1.AssistPipelineObservation{
		PipelineID:           id,
		Preferred:            preferred,
		Name:                 f.Name,
		Language:             f.Language,
		ConversationEngine:   f.ConversationEngine,
		ConversationLanguage: f.ConversationLanguage,
		STTEngine:            f.STTEngine,
		STTLanguage:          f.STTLanguage,
		TTSEngine:            f.TTSEngine,
		TTSLanguage:          f.TTSLanguage,
		TTSVoice:             f.TTSVoice,
		WakeWordEntity:       f.WakeWordEntity,
		WakeWordID:           f.WakeWordID,
		PreferLocalIntents:   f.PreferLocalIntents,
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.AssistPipeline)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotAssistPipeline)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	pipelines, preferred, err := e.client.ListAssistPipelines(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe Assist pipeline")
	}
	for _, p := range pipelines {
		if p.ID != extName {
			continue
		}
		setObservation(cr, p, preferred == p.ID)
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: pipelineMatches(p, desiredFields(cr)),
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.AssistPipeline)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotAssistPipeline)
	}
	cr.Status.SetConditions(xpv1.Creating())
	p, err := e.client.CreateAssistPipeline(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create Assist pipeline")
	}
	meta.SetExternalName(cr, p.ID)
	if p.Name == "" {
		setObservationFromSpec(cr, p.ID, false)
	} else {
		setObservation(cr, *p, false)
	}
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.AssistPipeline)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotAssistPipeline)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("AssistPipeline has no external-name")
	}
	preferred := cr.Status.AtProvider.Preferred
	p, err := e.client.UpdateAssistPipeline(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update Assist pipeline")
	}
	if p != nil && p.Name != "" {
		setObservation(cr, *p, preferred)
		if cr.Status.AtProvider.PipelineID == "" {
			cr.Status.AtProvider.PipelineID = extName
		}
	} else {
		setObservationFromSpec(cr, extName, preferred)
	}
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.AssistPipeline)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotAssistPipeline)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteAssistPipeline(ctx, extName); err != nil {
		if errors.Is(err, ha.ErrPreferredPipeline) {
			return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete AssistPipeline: Home Assistant refuses to delete the preferred pipeline; make another pipeline preferred first (for example with a PreferredAssistPipeline) and retry")
		}
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete Assist pipeline")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
