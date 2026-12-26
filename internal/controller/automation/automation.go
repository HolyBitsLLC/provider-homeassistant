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

package automation

import (
	"context"
	"encoding/json"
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
	errNotAutomation       = "managed resource is not an Automation custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
	component              = ha.ConfigComponentAutomation
)

// SetupGated registers the Automation controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Automation controller"))
		}
	}, v1alpha1.AutomationGroupVersionKind)
	return nil
}

// Setup wires the Automation controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.AutomationGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is spec.forProvider.configId, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.AutomationList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Automation")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.AutomationGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Automation{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Automation)
	if !ok {
		return nil, errors.New(errNotAutomation)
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

// AutomationClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type AutomationClient interface {
	GetConfigItem(ctx context.Context, component, configKey string) (json.RawMessage, bool, error)
	SaveConfigItem(ctx context.Context, component, configKey string, config json.RawMessage) error
	DeleteConfigItem(ctx context.Context, component, configKey string) error
}

type external struct {
	client AutomationClient
}

func desiredConfig(cr *v1alpha1.Automation) (json.RawMessage, error) {
	if strings.TrimSpace(cr.Spec.ForProvider.ConfigID) == "" {
		return nil, errors.New("spec.forProvider.configId is required")
	}
	raw, err := ha.PrepareConfigItem(component, cr.Spec.ForProvider.ConfigID, cr.Spec.ForProvider.Config.Raw)
	if err != nil {
		return nil, errors.Wrap(err, "invalid spec.forProvider.config")
	}
	return raw, nil
}

func stringField(raw json.RawMessage, key string) string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	field, ok := obj[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(field, &s); err != nil {
		return ""
	}
	return s
}

func setObservation(cr *v1alpha1.Automation, configID string, raw json.RawMessage) {
	cr.Status.AtProvider = v1alpha1.AutomationObservation{
		ConfigID:    configID,
		Alias:       stringField(raw, "alias"),
		Description: stringField(raw, "description"),
	}
}

// ValidateDesired exports desiredConfig for tests and callers that want to
// validate the spec without reconciling. It returns the config that would be
// posted to Home Assistant.
func ValidateDesired(cr *v1alpha1.Automation) (json.RawMessage, error) { return desiredConfig(cr) }

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Automation)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotAutomation)
	}
	desired, err := desiredConfig(cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create sets external-name to configId.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != cr.Spec.ForProvider.ConfigID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal spec.forProvider.configId %q; configId is immutable", extName, cr.Spec.ForProvider.ConfigID)
	}

	observed, found, err := e.client.GetConfigItem(ctx, component, extName)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe automation")
	}
	if !found {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	equal, err := ha.ConfigJSONEqual(component, desired, observed)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot compare automation config")
	}
	setObservation(cr, extName, observed)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: equal,
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Automation)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotAutomation)
	}
	desired, err := desiredConfig(cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	cr.Status.SetConditions(xpv1.Creating())
	configID := cr.Spec.ForProvider.ConfigID
	if err := e.client.SaveConfigItem(ctx, component, configID, desired); err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create automation")
	}
	meta.SetExternalName(cr, configID)
	setObservation(cr, configID, desired)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Automation)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotAutomation)
	}
	desired, err := desiredConfig(cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Automation has no external-name")
	}
	if extName != cr.Spec.ForProvider.ConfigID {
		return managed.ExternalUpdate{}, errors.Errorf("external-name %q must equal spec.forProvider.configId %q; configId is immutable", extName, cr.Spec.ForProvider.ConfigID)
	}
	if err := e.client.SaveConfigItem(ctx, component, extName, desired); err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update automation")
	}
	setObservation(cr, extName, desired)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Automation)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotAutomation)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteConfigItem(ctx, component, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete automation")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
