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

package integration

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
	"github.com/holybitsllc/provider-homeassistant/internal/steps"
)

const (
	errNotIntegration       = "managed resource is not an Integration custom resource"
	errTrackPCUsage         = "cannot track ProviderConfig usage"
	errNewClient            = "cannot create Home Assistant client"
	errNoProviderConfigRef  = "providerConfigRef is required"
	errObserveConfigEntries = "cannot observe Home Assistant config entries"
)

// SetupGated registers the Integration controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Integration controller"))
		}
	}, v1alpha1.IntegrationGroupVersionKind)
	return nil
}

// Setup wires the Integration controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.IntegrationGroupKind)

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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.IntegrationList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Integration")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.IntegrationGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Integration{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Integration)
	if !ok {
		return nil, errors.New(errNotIntegration)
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

// IntegrationClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type IntegrationClient interface {
	ListConfigEntries(ctx context.Context, domain string) ([]ha.ConfigEntry, error)
	GetConfigEntry(ctx context.Context, entryID string) (ha.ConfigEntry, bool, error)
	RunConfigFlow(ctx context.Context, domain string, steps map[string]map[string]any) (string, error)
	DeleteConfigEntry(ctx context.Context, entryID string) error
	SetConfigEntryDisabled(ctx context.Context, entryID string, disabled bool) error
	UpdateConfigEntryTitle(ctx context.Context, entryID, title string) error
}

type external struct {
	client    IntegrationClient
	kube      client.Client
	namespace string
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Integration)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotIntegration)
	}

	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create runs the config flow and sets external-name.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	entries, err := e.client.ListConfigEntries(ctx, cr.Spec.ForProvider.Domain)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, errObserveConfigEntries)
	}
	var found *ha.ConfigEntry
	for i := range entries {
		if entries[i].EntryID == extName {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		// The entry may exist under another domain (domain is immutable and
		// adoption may point at a mismatched entry). Never create a duplicate
		// in that case.
		entry, ok, err := e.client.GetConfigEntry(ctx, extName)
		if err != nil {
			return managed.ExternalObservation{}, errors.Wrap(err, errObserveConfigEntries)
		}
		if !ok {
			return managed.ExternalObservation{ResourceExists: false}, nil
		}
		if entry.Domain != "" && entry.Domain != cr.Spec.ForProvider.Domain {
			return managed.ExternalObservation{}, errors.Errorf("external-name %q identifies a %q config entry, but spec.forProvider.domain is %q; domain is immutable", extName, entry.Domain, cr.Spec.ForProvider.Domain)
		}
		found = &entry
	}

	populateObservation(cr, *found)

	// Record (or detect changes to) the create-time steps digest. Only
	// non-sensitive spec steps are digested; sensitive values are never hashed
	// or stored in status.
	desiredHash := steps.Hash(cr.Spec.ForProvider.Steps)
	if cr.Status.AtProvider.StepsHash == "" {
		cr.Status.AtProvider.StepsHash = desiredHash
	} else if cr.Status.AtProvider.StepsHash != desiredHash {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.steps changed since this Integration was created: Home Assistant config entry inputs cannot be updated in place; delete and recreate the Integration, or restore the previous steps")
	}

	upToDate := true
	if cr.Spec.ForProvider.TitleOverride != nil && found.Title != *cr.Spec.ForProvider.TitleOverride {
		upToDate = false
	}
	if cr.Spec.ForProvider.Disabled != nil {
		currentDisabled := found.DisabledBy != nil
		if *cr.Spec.ForProvider.Disabled != currentDisabled {
			upToDate = false
		}
	}

	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: upToDate,
	}, nil
}

func populateObservation(cr *v1alpha1.Integration, entry ha.ConfigEntry) {
	disabledBy := ""
	if entry.DisabledBy != nil {
		disabledBy = *entry.DisabledBy
	}
	reason := ""
	if entry.Reason != nil {
		reason = *entry.Reason
	}
	cr.Status.AtProvider.EntryID = entry.EntryID
	cr.Status.AtProvider.Domain = entry.Domain
	cr.Status.AtProvider.Title = entry.Title
	cr.Status.AtProvider.State = entry.State
	cr.Status.AtProvider.Source = entry.Source
	cr.Status.AtProvider.DisabledBy = disabledBy
	cr.Status.AtProvider.Reason = reason
	cr.Status.AtProvider.ErrorReason = entry.ObservedErrorReason()
}

// mergedSteps decodes spec steps and merges the referenced sensitive Secret.
// Values are never logged or returned in errors.
func (e *external) mergedSteps(ctx context.Context, cr *v1alpha1.Integration) (map[string]map[string]any, error) {
	base, err := steps.Decode(cr.Spec.ForProvider.Steps)
	if err != nil {
		return nil, err
	}
	sensitive := map[string]map[string]any{}
	if ref := cr.Spec.ForProvider.SensitiveStepsSecretRef; ref != nil {
		data, _, err := providerconfig.ReadSecretKey(ctx, e.kube, e.namespace, ref)
		if err != nil {
			return nil, errors.Wrap(err, "cannot read sensitiveStepsSecretRef")
		}
		sensitive, err = steps.DecodeSensitive(data)
		if err != nil {
			return nil, err
		}
	}
	return steps.Merge(base, sensitive), nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Integration)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotIntegration)
	}
	cr.Status.SetConditions(xpv1.Creating())

	merged, err := e.mergedSteps(ctx, cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}

	entryID, err := e.client.RunConfigFlow(ctx, cr.Spec.ForProvider.Domain, merged)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrapf(err, "cannot create %s config entry", cr.Spec.ForProvider.Domain)
	}
	meta.SetExternalName(cr, entryID)

	cr.Status.AtProvider.EntryID = entryID
	cr.Status.AtProvider.Domain = cr.Spec.ForProvider.Domain
	cr.Status.AtProvider.Title = ""
	cr.Status.AtProvider.StepsHash = steps.Hash(cr.Spec.ForProvider.Steps)

	// Best effort: read back the new entry so status is populated immediately.
	if entries, err := e.client.ListConfigEntries(ctx, cr.Spec.ForProvider.Domain); err == nil {
		for i := range entries {
			if entries[i].EntryID == entryID {
				populateObservation(cr, entries[i])
				cr.Status.AtProvider.StepsHash = steps.Hash(cr.Spec.ForProvider.Steps)
				break
			}
		}
	}
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Integration)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotIntegration)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Integration has no external-name")
	}

	// Steps cannot be updated by Home Assistant. Observe already rejects step
	// changes, but guard here too so Update can never silently ignore them.
	if desiredHash := steps.Hash(cr.Spec.ForProvider.Steps); cr.Status.AtProvider.StepsHash != "" && cr.Status.AtProvider.StepsHash != desiredHash {
		return managed.ExternalUpdate{}, errors.New("spec.forProvider.steps changed since this Integration was created: delete and recreate the Integration")
	}

	if cr.Spec.ForProvider.TitleOverride != nil && cr.Status.AtProvider.Title != *cr.Spec.ForProvider.TitleOverride {
		if err := e.client.UpdateConfigEntryTitle(ctx, extName, *cr.Spec.ForProvider.TitleOverride); err != nil {
			return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update Integration title")
		}
		cr.Status.AtProvider.Title = *cr.Spec.ForProvider.TitleOverride
	}
	if cr.Spec.ForProvider.Disabled != nil {
		currentDisabled := cr.Status.AtProvider.DisabledBy != ""
		if *cr.Spec.ForProvider.Disabled != currentDisabled {
			if err := e.client.SetConfigEntryDisabled(ctx, extName, *cr.Spec.ForProvider.Disabled); err != nil {
				return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update Integration disabled state")
			}
			if *cr.Spec.ForProvider.Disabled {
				cr.Status.AtProvider.DisabledBy = "user"
			} else {
				cr.Status.AtProvider.DisabledBy = ""
			}
		}
	}
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Integration)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotIntegration)
	}
	cr.Status.SetConditions(xpv1.Deleting())

	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteConfigEntry(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete Integration")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
