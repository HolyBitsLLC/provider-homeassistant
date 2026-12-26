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

package entitysettings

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
	errNotEntitySettings   = "managed resource is not an EntitySettings custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the EntitySettings controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup EntitySettings controller"))
		}
	}, v1alpha1.EntitySettingsGroupVersionKind)
	return nil
}

// Setup wires the EntitySettings controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.EntitySettingsGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is spec.forProvider.entityId, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.EntitySettingsList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for EntitySettings")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.EntitySettingsGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.EntitySettings{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.EntitySettings)
	if !ok {
		return nil, errors.New(errNotEntitySettings)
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

// EntitySettingsClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type EntitySettingsClient interface {
	GetEntityRegistryEntry(ctx context.Context, entityID string) (*ha.EntityRegistryEntry, error)
	UpdateEntityRegistryEntry(ctx context.Context, entityID string, update ha.EntityRegistryUpdate) (*ha.EntityRegistryEntry, error)
}

type external struct {
	client EntitySettingsClient
}

func optionalStringUpdate(desired *string) *ha.OptionalString {
	if desired == nil {
		return nil
	}
	if *desired == "" {
		return &ha.OptionalString{}
	}
	v := *desired
	return &ha.OptionalString{Value: &v}
}

func optionalStringEqual(observed, desired *string) bool {
	return ha.StringPtrValue(observed, "") == ha.StringPtrValue(desired, "")
}

func buildUpdate(p v1alpha1.EntitySettingsParameters) ha.EntityRegistryUpdate {
	var upd ha.EntityRegistryUpdate
	if p.Name != nil {
		upd.Name = optionalStringUpdate(p.Name)
	}
	if p.Icon != nil {
		upd.Icon = optionalStringUpdate(p.Icon)
	}
	if p.AreaID != nil {
		upd.AreaID = optionalStringUpdate(p.AreaID)
	}
	if p.Labels != nil {
		l := append([]string(nil), p.Labels...)
		upd.Labels = &l
	}
	if p.Aliases != nil {
		a := append([]string(nil), p.Aliases...)
		upd.Aliases = &a
	}
	if p.Hidden != nil {
		v := *p.Hidden
		upd.Hidden = &v
	}
	if p.Disabled != nil {
		v := *p.Disabled
		upd.Disabled = &v
	}
	return upd
}

func hasUpdate(upd ha.EntityRegistryUpdate) bool {
	return upd.Name != nil || upd.Icon != nil || upd.AreaID != nil || upd.Labels != nil ||
		upd.Aliases != nil || upd.Hidden != nil || upd.Disabled != nil
}

func needsUpdate(entry *ha.EntityRegistryEntry, p v1alpha1.EntitySettingsParameters) bool {
	if p.Name != nil && !optionalStringEqual(entry.Name, p.Name) {
		return true
	}
	if p.Icon != nil && !optionalStringEqual(entry.Icon, p.Icon) {
		return true
	}
	if p.AreaID != nil && !optionalStringEqual(entry.AreaID, p.AreaID) {
		return true
	}
	if p.Labels != nil && !ha.StringSetEqual(entry.Labels, p.Labels) {
		return true
	}
	if p.Aliases != nil && !ha.StringSetEqual(entry.ObservedAliases(), p.Aliases) {
		return true
	}
	if p.Hidden != nil && (entry.HiddenBy != nil) != *p.Hidden {
		return true
	}
	if p.Disabled != nil && (entry.DisabledBy != nil) != *p.Disabled {
		return true
	}
	return false
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func fillObservation(cr *v1alpha1.EntitySettings, entry *ha.EntityRegistryEntry) {
	hidden := entry.HiddenBy != nil
	disabled := entry.DisabledBy != nil
	aliases := entry.ObservedAliases()
	if aliases == nil {
		aliases = nil
	}
	cr.Status.AtProvider = v1alpha1.EntitySettingsObservation{
		EntityID:     entry.EntityID,
		RegistryID:   entry.ID,
		Platform:     entry.Platform,
		OriginalName: entry.OriginalName,
		Name:         copyStringPtr(entry.Name),
		Icon:         copyStringPtr(entry.Icon),
		AreaID:       copyStringPtr(entry.AreaID),
		Labels:       append([]string(nil), entry.Labels...),
		Aliases:      aliases,
		Hidden:       &hidden,
		Disabled:     &disabled,
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.EntitySettings)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotEntitySettings)
	}
	if meta.WasDeleted(cr) {
		// Delete is a no-op; never block finalizer removal if the entity or
		// spec changed before deletion.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.EntityID) == "" {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.entityId is required")
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != p.EntityID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal spec.forProvider.entityId %q; entityId is immutable", extName, p.EntityID)
	}

	entry, err := e.client.GetEntityRegistryEntry(ctx, p.EntityID)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			return managed.ExternalObservation{}, errors.Errorf("entity %q does not exist in the Home Assistant entity registry; EntitySettings can only manage existing entities", p.EntityID)
		}
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe Home Assistant entity registry entry")
	}
	fillObservation(cr, entry)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: !needsUpdate(entry, p),
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.EntitySettings)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotEntitySettings)
	}
	cr.Status.SetConditions(xpv1.Creating())
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.EntityID) == "" {
		return managed.ExternalCreation{}, errors.New("spec.forProvider.entityId is required")
	}
	entry, err := e.client.GetEntityRegistryEntry(ctx, p.EntityID)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			return managed.ExternalCreation{}, errors.Errorf("entity %q does not exist in the Home Assistant entity registry; EntitySettings cannot create entities", p.EntityID)
		}
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot adopt Home Assistant entity registry entry")
	}
	meta.SetExternalName(cr, p.EntityID)
	fillObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.EntitySettings)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotEntitySettings)
	}
	p := cr.Spec.ForProvider
	upd := buildUpdate(p)
	if !hasUpdate(upd) {
		return managed.ExternalUpdate{}, nil
	}
	entry, err := e.client.UpdateEntityRegistryEntry(ctx, p.EntityID, upd)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update Home Assistant entity registry entry")
	}
	fillObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.EntitySettings)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotEntitySettings)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	// Home Assistant entities are owned by integrations and cannot be safely
	// deleted through the registry API; deleting an EntitySettings leaves the
	// entity and its current overrides unchanged.
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
