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

package integrationsubentry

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
	"github.com/holybitsllc/provider-homeassistant/internal/steps"
)

const (
	errNotIntegrationSubentry = "managed resource is not an IntegrationSubentry custom resource"
	errTrackPCUsage           = "cannot track ProviderConfig usage"
	errNewClient              = "cannot create Home Assistant client"
	errNoProviderConfigRef    = "providerConfigRef is required"
)

// SetupGated registers the IntegrationSubentry controller with safe-start
// gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup IntegrationSubentry controller"))
		}
	}, v1alpha1.IntegrationSubentryGroupVersionKind)
	return nil
}

// Setup wires the IntegrationSubentry controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.IntegrationSubentryGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is <entry_id>/<subentry_id>, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.IntegrationSubentryList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for IntegrationSubentry")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.IntegrationSubentryGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.IntegrationSubentry{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.IntegrationSubentry)
	if !ok {
		return nil, errors.New(errNotIntegrationSubentry)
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

// IntegrationSubentryClient is the subset of the Home Assistant client used by
// this controller. *ha.Client satisfies it.
type IntegrationSubentryClient interface {
	ListConfigSubentries(ctx context.Context, entryID string) ([]ha.ConfigSubentry, error)
	UpdateConfigSubentryTitle(ctx context.Context, entryID, subentryID, title string) error
	DeleteConfigSubentry(ctx context.Context, entryID, subentryID string) error
	RunSubentryFlow(ctx context.Context, entryID, subentryType string, steps map[string]map[string]any) (ha.SubentryFlowOutcome, error)
}

type external struct {
	client    IntegrationSubentryClient
	kube      client.Client
	namespace string
}

func parseExternalName(extName string) (string, string, error) {
	parts := strings.SplitN(extName, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", errors.Errorf("external-name %q must have the form <entry_id>/<subentry_id>", extName)
	}
	return parts[0], parts[1], nil
}

func formatExternalName(entryID, subentryID string) string {
	return entryID + "/" + subentryID
}

func (e *external) mergedSteps(ctx context.Context, cr *v1alpha1.IntegrationSubentry) (map[string]map[string]any, error) {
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

func fillObservation(cr *v1alpha1.IntegrationSubentry, entryID string, sub ha.ConfigSubentry, stepsHash string) {
	uniqueID := ""
	if sub.UniqueID != nil {
		uniqueID = *sub.UniqueID
	}
	cr.Status.AtProvider = v1alpha1.IntegrationSubentryObservation{
		EntryID:      entryID,
		SubentryID:   sub.SubentryID,
		SubentryType: sub.SubentryType,
		Title:        sub.Title,
		UniqueID:     uniqueID,
		StepsHash:    stepsHash,
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.IntegrationSubentry)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotIntegrationSubentry)
	}
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.EntryID) == "" || strings.TrimSpace(p.SubentryType) == "" {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.entryId and subentryType are required")
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	entryID, subentryID, err := parseExternalName(extName)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	if entryID != p.EntryID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q refers to config entry %q, but spec.forProvider.entryId is %q; entryId is immutable", extName, entryID, p.EntryID)
	}

	subentries, err := e.client.ListConfigSubentries(ctx, entryID)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			// The owning config entry (and therefore the subentry) is gone.
			return managed.ExternalObservation{ResourceExists: false}, nil
		}
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe Home Assistant config subentries")
	}
	var found *ha.ConfigSubentry
	for i := range subentries {
		if subentries[i].SubentryID == subentryID {
			found = &subentries[i]
			break
		}
	}
	if found == nil {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if found.SubentryType != "" && found.SubentryType != p.SubentryType {
		return managed.ExternalObservation{}, errors.Errorf("subentry %s/%s has type %q, but spec.forProvider.subentryType is %q; subentryType is immutable", entryID, subentryID, found.SubentryType, p.SubentryType)
	}

	desiredHash := steps.Hash(p.Steps)
	if cr.Status.AtProvider.StepsHash == "" {
		cr.Status.AtProvider.StepsHash = desiredHash
	} else if cr.Status.AtProvider.StepsHash != desiredHash {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.steps changed since this IntegrationSubentry was created: Home Assistant subentry inputs cannot be updated in place; delete and recreate the IntegrationSubentry, or restore the previous steps")
	}

	fillObservation(cr, entryID, *found, cr.Status.AtProvider.StepsHash)
	if cr.Status.AtProvider.SubentryType == "" {
		cr.Status.AtProvider.SubentryType = p.SubentryType
	}
	upToDate := true
	if p.Title != nil && found.Title != *p.Title {
		upToDate = false
	}
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: upToDate,
	}, nil
}

func selectNewSubentry(before, after []ha.ConfigSubentry, subentryType string, outcome ha.SubentryFlowOutcome) (*ha.ConfigSubentry, error) {
	beforeIDs := make(map[string]bool, len(before))
	for _, s := range before {
		beforeIDs[s.SubentryID] = true
	}
	var candidates []ha.ConfigSubentry
	for _, s := range after {
		if beforeIDs[s.SubentryID] {
			continue
		}
		if s.SubentryType != "" && s.SubentryType != subentryType {
			continue
		}
		candidates = append(candidates, s)
	}
	if len(candidates) == 0 {
		return nil, errors.Errorf("Home Assistant created the %q subentry but it did not appear in config_entries/subentries/list", subentryType)
	}
	if outcome.UniqueID != nil && *outcome.UniqueID != "" {
		var matched []ha.ConfigSubentry
		for _, s := range candidates {
			if s.UniqueID != nil && *s.UniqueID == *outcome.UniqueID {
				matched = append(matched, s)
			}
		}
		if len(matched) > 0 {
			candidates = matched
		}
	}
	if outcome.Title != "" && len(candidates) > 1 {
		var matched []ha.ConfigSubentry
		for _, s := range candidates {
			if s.Title == outcome.Title {
				matched = append(matched, s)
			}
		}
		if len(matched) > 0 {
			candidates = matched
		}
	}
	if len(candidates) == 0 {
		return nil, errors.Errorf("Home Assistant created the %q subentry but a new subentry could not be identified", subentryType)
	}
	if len(candidates) > 1 {
		return nil, errors.Errorf("Home Assistant created the %q subentry but multiple new subentries match; cannot determine subentry_id", subentryType)
	}
	s := candidates[0]
	return &s, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.IntegrationSubentry)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotIntegrationSubentry)
	}
	cr.Status.SetConditions(xpv1.Creating())
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.EntryID) == "" || strings.TrimSpace(p.SubentryType) == "" {
		return managed.ExternalCreation{}, errors.New("spec.forProvider.entryId and subentryType are required")
	}

	merged, err := e.mergedSteps(ctx, cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	before, err := e.client.ListConfigSubentries(ctx, p.EntryID)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot list Home Assistant config subentries before creating subentry")
	}
	outcome, err := e.client.RunSubentryFlow(ctx, p.EntryID, p.SubentryType, merged)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrapf(err, "cannot create %s subentry for config entry %s", p.SubentryType, p.EntryID)
	}
	after, err := e.client.ListConfigSubentries(ctx, p.EntryID)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot list Home Assistant config subentries after creating subentry")
	}
	sub, err := selectNewSubentry(before, after, p.SubentryType, outcome)
	if err != nil {
		return managed.ExternalCreation{}, err
	}

	meta.SetExternalName(cr, formatExternalName(p.EntryID, sub.SubentryID))
	if sub.SubentryType == "" {
		sub.SubentryType = p.SubentryType
	}
	fillObservation(cr, p.EntryID, *sub, steps.Hash(p.Steps))
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.IntegrationSubentry)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotIntegrationSubentry)
	}
	p := cr.Spec.ForProvider
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("IntegrationSubentry has no external-name")
	}
	entryID, subentryID, err := parseExternalName(extName)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	if entryID != p.EntryID {
		return managed.ExternalUpdate{}, errors.Errorf("external-name %q refers to config entry %q, but spec.forProvider.entryId is %q", extName, entryID, p.EntryID)
	}
	if desiredHash := steps.Hash(p.Steps); cr.Status.AtProvider.StepsHash != "" && cr.Status.AtProvider.StepsHash != desiredHash {
		return managed.ExternalUpdate{}, errors.New("spec.forProvider.steps changed since this IntegrationSubentry was created: delete and recreate the IntegrationSubentry")
	}
	if p.Title == nil {
		return managed.ExternalUpdate{}, nil
	}
	if cr.Status.AtProvider.Title == *p.Title {
		return managed.ExternalUpdate{}, nil
	}
	if err := e.client.UpdateConfigSubentryTitle(ctx, entryID, subentryID, *p.Title); err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update IntegrationSubentry title")
	}
	cr.Status.AtProvider.Title = *p.Title
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.IntegrationSubentry)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotIntegrationSubentry)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	entryID, subentryID, err := parseExternalName(extName)
	if err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete IntegrationSubentry")
	}
	if err := e.client.DeleteConfigSubentry(ctx, entryID, subentryID); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete IntegrationSubentry")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
