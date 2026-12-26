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

package entitylabel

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
	errNotEntityLabel      = "managed resource is not an EntityLabel custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the EntityLabel controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup EntityLabel controller"))
		}
	}, v1alpha1.EntityLabelGroupVersionKind)
	return nil
}

// Setup wires the EntityLabel controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.EntityLabelGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is <entityId>/<labelId>, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.EntityLabelList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for EntityLabel")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.EntityLabelGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.EntityLabel{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.EntityLabel)
	if !ok {
		return nil, errors.New(errNotEntityLabel)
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

// EntityLabelClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type EntityLabelClient interface {
	GetEntityRegistryEntry(ctx context.Context, entityID string) (*ha.EntityRegistryEntry, error)
	UpdateEntityRegistryEntry(ctx context.Context, entityID string, update ha.EntityRegistryUpdate) (*ha.EntityRegistryEntry, error)
}

type external struct {
	client EntityLabelClient
}

// ExternalName returns the canonical external-name <entityId>/<labelId>.
func ExternalName(entityID, labelID string) string {
	return entityID + "/" + labelID
}

// ParseExternalName splits an EntityLabel external-name into entity_id and
// label_id. Both parts must be non-empty and neither may contain a slash.
func ParseExternalName(extName string) (entityID, labelID string, err error) {
	entityID, labelID, ok := strings.Cut(extName, "/")
	if !ok || entityID == "" || labelID == "" || strings.Contains(labelID, "/") {
		return "", "", errors.Errorf("invalid EntityLabel external-name %q; expected <entityId>/<labelId>", extName)
	}
	return entityID, labelID, nil
}

func validateSpec(cr *v1alpha1.EntityLabel) error {
	if strings.TrimSpace(cr.Spec.ForProvider.EntityID) == "" {
		return errors.New("spec.forProvider.entityId is required")
	}
	if strings.TrimSpace(cr.Spec.ForProvider.LabelID) == "" {
		return errors.New("spec.forProvider.labelId is required")
	}
	return nil
}

func setObservation(cr *v1alpha1.EntityLabel, entityID, labelID string, labels []string) {
	cr.Status.AtProvider = v1alpha1.EntityLabelObservation{
		EntityID: entityID,
		LabelID:  labelID,
		Labels:   append([]string(nil), labels...),
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.EntityLabel)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotEntityLabel)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create verifies the entity and sets external-name.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	entityID, labelID, err := ParseExternalName(extName)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	if entityID != cr.Spec.ForProvider.EntityID || labelID != cr.Spec.ForProvider.LabelID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal %q; entityId and labelId are immutable", extName, ExternalName(cr.Spec.ForProvider.EntityID, cr.Spec.ForProvider.LabelID))
	}

	entry, err := e.client.GetEntityRegistryEntry(ctx, entityID)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			return managed.ExternalObservation{ResourceExists: false}, nil
		}
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe entity for EntityLabel")
	}
	setObservation(cr, entityID, labelID, entry.Labels)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: slices.Contains(entry.Labels, labelID),
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.EntityLabel)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotEntityLabel)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	cr.Status.SetConditions(xpv1.Creating())
	entityID := cr.Spec.ForProvider.EntityID
	labelID := cr.Spec.ForProvider.LabelID

	entry, err := e.client.GetEntityRegistryEntry(ctx, entityID)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			return managed.ExternalCreation{}, errors.Errorf("entity %q does not exist; EntityLabel only labels an existing entity", entityID)
		}
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot read entity for EntityLabel")
	}
	labels := append([]string(nil), entry.Labels...)
	if !slices.Contains(labels, labelID) {
		labels = ha.AddLabel(labels, labelID)
		updated, err := e.client.UpdateEntityRegistryEntry(ctx, entityID, ha.EntityRegistryUpdate{Labels: &labels})
		if err != nil {
			return managed.ExternalCreation{}, errors.Wrapf(err, "cannot add label %q to entity %q", labelID, entityID)
		}
		if updated != nil {
			if updated.Labels != nil {
				labels = append([]string(nil), updated.Labels...)
			}
			if !slices.Contains(updated.Labels, labelID) {
				return managed.ExternalCreation{}, errors.Errorf("Home Assistant did not retain label %q on entity %q; verify the label exists in the label registry", labelID, entityID)
			}
		}
	}
	meta.SetExternalName(cr, ExternalName(entityID, labelID))
	setObservation(cr, entityID, labelID, labels)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.EntityLabel)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotEntityLabel)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("EntityLabel has no external-name")
	}
	entityID, labelID, err := ParseExternalName(extName)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	if entityID != cr.Spec.ForProvider.EntityID || labelID != cr.Spec.ForProvider.LabelID {
		return managed.ExternalUpdate{}, errors.Errorf("external-name %q must equal %q; entityId and labelId are immutable", extName, ExternalName(cr.Spec.ForProvider.EntityID, cr.Spec.ForProvider.LabelID))
	}
	entry, err := e.client.GetEntityRegistryEntry(ctx, entityID)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			return managed.ExternalUpdate{}, errors.Errorf("entity %q does not exist", entityID)
		}
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot read entity for EntityLabel")
	}
	labels := append([]string(nil), entry.Labels...)
	if !slices.Contains(labels, labelID) {
		labels = ha.AddLabel(labels, labelID)
		updated, err := e.client.UpdateEntityRegistryEntry(ctx, entityID, ha.EntityRegistryUpdate{Labels: &labels})
		if err != nil {
			return managed.ExternalUpdate{}, errors.Wrapf(err, "cannot add label %q to entity %q", labelID, entityID)
		}
		if updated != nil {
			if updated.Labels != nil {
				labels = append([]string(nil), updated.Labels...)
			}
			if !slices.Contains(updated.Labels, labelID) {
				return managed.ExternalUpdate{}, errors.Errorf("Home Assistant did not retain label %q on entity %q; verify the label exists in the label registry", labelID, entityID)
			}
		}
	}
	setObservation(cr, entityID, labelID, labels)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.EntityLabel)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotEntityLabel)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	entityID, labelID, err := ParseExternalName(extName)
	if err != nil {
		return managed.ExternalDelete{}, err
	}
	entry, err := e.client.GetEntityRegistryEntry(ctx, entityID)
	if err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			return managed.ExternalDelete{}, nil
		}
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot read entity for EntityLabel deletion")
	}
	if !slices.Contains(entry.Labels, labelID) {
		return managed.ExternalDelete{}, nil
	}
	labels := ha.RemoveLabel(entry.Labels, labelID)
	if _, err := e.client.UpdateEntityRegistryEntry(ctx, entityID, ha.EntityRegistryUpdate{Labels: &labels}); err != nil {
		if errors.Is(err, ha.ErrNotFound) {
			return managed.ExternalDelete{}, nil
		}
		return managed.ExternalDelete{}, errors.Wrapf(err, "cannot remove label %q from entity %q", labelID, entityID)
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
