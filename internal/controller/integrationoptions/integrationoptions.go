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

package integrationoptions

import (
	"context"
	"fmt"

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
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/providerconfig"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
	"github.com/holybitsllc/provider-homeassistant/internal/steps"
)

const (
	errNotIntegrationOptions = "managed resource is not an IntegrationOptions custom resource"
	errTrackPCUsage          = "cannot track ProviderConfig usage"
	errNewClient             = "cannot create Home Assistant client"
	errNoProviderConfigRef   = "providerConfigRef is required"
)

// SetupGated registers the IntegrationOptions controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup IntegrationOptions controller"))
		}
	}, v1alpha1.IntegrationOptionsGroupVersionKind)
	return nil
}

// Setup wires the IntegrationOptions controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.IntegrationOptionsGroupKind)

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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.IntegrationOptionsList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for IntegrationOptions")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.IntegrationOptionsGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.IntegrationOptions{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.IntegrationOptions)
	if !ok {
		return nil, errors.New(errNotIntegrationOptions)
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
	return &external{client: cl, kube: c.kube, namespace: cr.GetNamespace()}, nil
}

// OptionsClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type OptionsClient interface {
	GetConfigEntry(ctx context.Context, entryID string) (ha.ConfigEntry, bool, error)
	ReadOptionsForm(ctx context.Context, entryID string) (*ha.OptionsForm, error)
	RunOptionsFlow(ctx context.Context, entryID string, steps map[string]map[string]any) error
}

type external struct {
	client    OptionsClient
	kube      client.Client
	namespace string
}

func (e *external) resolveEntryID(ctx context.Context, cr *v1alpha1.IntegrationOptions) (string, error) {
	if cr.Spec.ForProvider.EntryID != "" {
		return cr.Spec.ForProvider.EntryID, nil
	}
	if cr.Spec.ForProvider.EntryRef == nil {
		return "", errors.New("either spec.forProvider.entryId or spec.forProvider.entryRef is required")
	}
	ref := cr.Spec.ForProvider.EntryRef
	integration := &v1alpha1.Integration{}
	if err := e.kube.Get(ctx, types.NamespacedName{Name: ref.Name, Namespace: e.namespace}, integration); err != nil {
		return "", errors.Wrapf(err, "cannot get referenced Integration %s/%s", e.namespace, ref.Name)
	}
	entryID := meta.GetExternalName(integration)
	if entryID == "" {
		entryID = integration.Status.AtProvider.EntryID
	}
	if entryID == "" {
		return "", errors.Errorf("referenced Integration %s/%s has no external-name or status.atProvider.entryId yet", e.namespace, ref.Name)
	}
	return entryID, nil
}

// desiredSteps returns the merged desired steps and a digest of the desired
// state. The digest covers spec steps and the referenced Secret's identity and
// resourceVersion, never its contents.
func (e *external) desiredSteps(ctx context.Context, cr *v1alpha1.IntegrationOptions) (map[string]map[string]any, string, error) {
	base, err := steps.Decode(cr.Spec.ForProvider.Steps)
	if err != nil {
		return nil, "", err
	}
	sensitive := map[string]map[string]any{}
	descriptor := ""
	if ref := cr.Spec.ForProvider.SensitiveStepsSecretRef; ref != nil {
		data, rv, err := providerconfig.ReadSecretKey(ctx, e.kube, e.namespace, ref)
		if err != nil {
			return nil, "", errors.Wrap(err, "cannot read sensitiveStepsSecretRef")
		}
		sensitive, err = steps.DecodeSensitive(data)
		if err != nil {
			return nil, "", err
		}
		ns := ref.Namespace
		if ns == "" {
			ns = e.namespace
		}
		descriptor = fmt.Sprintf("%s/%s/%s@%s", ns, ref.Name, ref.Key, rv)
	}
	return steps.Merge(base, sensitive), steps.Digest(cr.Spec.ForProvider.Steps, descriptor), nil
}

// optionsDrift reports whether a managed field of the first form differs from
// its observed current value.
func optionsDrift(form *ha.OptionsForm, desired map[string]map[string]any) bool {
	step, ok := desired[form.StepID]
	if !ok {
		return false
	}
	for field, want := range step {
		got, exists := form.Current[field]
		if want == nil {
			if exists {
				return true
			}
			continue
		}
		if !exists || !ha.ValuesEqual(want, got) {
			return true
		}
	}
	return false
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.IntegrationOptions)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotIntegrationOptions)
	}

	entryID, err := e.resolveEntryID(ctx, cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create sets external-name to the config entry_id and
		// applies/validates the options flow.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != entryID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q does not match resolved config entry %q; entryId is immutable (delete and recreate the IntegrationOptions resource)", extName, entryID)
	}

	entry, exists, err := e.client.GetConfigEntry(ctx, entryID)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe config entry for IntegrationOptions")
	}
	if !exists {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if !entry.SupportsOptions {
		return managed.ExternalObservation{}, errors.Errorf("config entry %q (domain %q) does not support an options flow", entryID, entry.Domain)
	}

	desired, digest, err := e.desiredSteps(ctx, cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}

	form, err := e.client.ReadOptionsForm(ctx, entryID)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot read options flow")
	}

	cr.Status.AtProvider.EntryID = entryID
	cr.Status.AtProvider.StepID = form.StepID

	drift := false
	if len(desired) > 0 {
		observable := true
		for stepID := range desired {
			if stepID != form.StepID {
				observable = false
			}
		}
		switch {
		case cr.Status.AtProvider.StepsHash == "":
			if !observable || optionsDrift(form, desired) {
				// Apply once on first observation/adoption; the digest is
				// recorded after Update succeeds.
				drift = true
			} else {
				cr.Status.AtProvider.StepsHash = digest
			}
		case cr.Status.AtProvider.StepsHash != digest:
			drift = true
		case optionsDrift(form, desired):
			drift = true
		}
	} else {
		cr.Status.AtProvider.StepsHash = digest
	}

	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: !drift,
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.IntegrationOptions)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotIntegrationOptions)
	}
	cr.Status.SetConditions(xpv1.Creating())

	entryID, err := e.resolveEntryID(ctx, cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	if extName := meta.GetExternalName(cr); extName != "" && extName != entryID {
		return managed.ExternalCreation{}, errors.Errorf("external-name %q does not match resolved config entry %q", extName, entryID)
	}

	entry, exists, err := e.client.GetConfigEntry(ctx, entryID)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot get config entry for IntegrationOptions")
	}
	if !exists {
		return managed.ExternalCreation{}, errors.Errorf("config entry %q not found; create or adopt the Integration first", entryID)
	}
	if !entry.SupportsOptions {
		return managed.ExternalCreation{}, errors.Errorf("config entry %q (domain %q) does not support an options flow", entryID, entry.Domain)
	}

	desired, digest, err := e.desiredSteps(ctx, cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}

	meta.SetExternalName(cr, entryID)
	cr.Status.AtProvider.EntryID = entryID

	if len(desired) == 0 {
		form, err := e.client.ReadOptionsForm(ctx, entryID)
		if err != nil {
			return managed.ExternalCreation{}, errors.Wrap(err, "cannot read options flow")
		}
		cr.Status.AtProvider.StepID = form.StepID
	} else {
		if err := e.client.RunOptionsFlow(ctx, entryID, desired); err != nil {
			return managed.ExternalCreation{}, errors.Wrap(err, "cannot apply options flow")
		}
	}
	cr.Status.AtProvider.StepsHash = digest
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.IntegrationOptions)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotIntegrationOptions)
	}
	entryID, err := e.resolveEntryID(ctx, cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	if extName := meta.GetExternalName(cr); extName != entryID {
		return managed.ExternalUpdate{}, errors.Errorf("external-name %q does not match resolved config entry %q", extName, entryID)
	}

	desired, digest, err := e.desiredSteps(ctx, cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	if len(desired) == 0 {
		form, err := e.client.ReadOptionsForm(ctx, entryID)
		if err != nil {
			return managed.ExternalUpdate{}, errors.Wrap(err, "cannot read options flow")
		}
		cr.Status.AtProvider.StepID = form.StepID
	} else {
		if err := e.client.RunOptionsFlow(ctx, entryID, desired); err != nil {
			return managed.ExternalUpdate{}, errors.Wrap(err, "cannot apply options flow")
		}
	}
	cr.Status.AtProvider.EntryID = entryID
	cr.Status.AtProvider.StepsHash = digest
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.IntegrationOptions)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotIntegrationOptions)
	}
	// IntegrationOptions is a no-op delete: options are left unchanged in Home
	// Assistant (matching the behavior of the Terraform provider).
	cr.Status.SetConditions(xpv1.Deleting())
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
