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

package dashboard

import (
	"bytes"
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
	errNotDashboard        = "managed resource is not a Dashboard custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the Dashboard controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Dashboard controller"))
		}
	}, v1alpha1.DashboardGroupVersionKind)
	return nil
}

// Setup wires the Dashboard controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.DashboardGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is spec.forProvider.urlPath, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.DashboardList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Dashboard")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.DashboardGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Dashboard{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Dashboard)
	if !ok {
		return nil, errors.New(errNotDashboard)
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

// DashboardClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type DashboardClient interface {
	ListDashboards(ctx context.Context) ([]ha.DashboardEntry, error)
	CreateDashboard(ctx context.Context, fields ha.DashboardFields) (*ha.DashboardEntry, error)
	UpdateDashboard(ctx context.Context, dashboardID string, update ha.DashboardUpdate) (*ha.DashboardEntry, error)
	DeleteDashboard(ctx context.Context, dashboardID string) error
	GetDashboardConfig(ctx context.Context, urlPath string) ([]byte, bool, error)
	SaveDashboardConfig(ctx context.Context, urlPath string, config []byte) error
	DeleteDashboardConfig(ctx context.Context, urlPath string) error
}

type external struct {
	client DashboardClient
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func validateSpec(cr *v1alpha1.Dashboard) error {
	if strings.TrimSpace(cr.Spec.ForProvider.URLPath) == "" {
		return errors.New("spec.forProvider.urlPath is required")
	}
	if strings.TrimSpace(cr.Spec.ForProvider.Title) == "" {
		return errors.New("spec.forProvider.title is required")
	}
	return nil
}

// desiredConfig validates the optional dashboard config object and returns the
// raw object bytes to save. A nil Config means the dashboard config is not
// managed.
func desiredConfig(cr *v1alpha1.Dashboard) ([]byte, error) {
	if cr.Spec.ForProvider.Config == nil {
		return nil, nil
	}
	raw := bytes.TrimSpace(cr.Spec.ForProvider.Config.Raw)
	if _, err := ha.DecodeJSONObject(raw); err != nil {
		return nil, errors.Wrap(err, "spec.forProvider.config must be a JSON object")
	}
	return append([]byte(nil), raw...), nil
}

func configsEqual(desired, observed []byte) (bool, error) {
	var want, got any
	if err := json.Unmarshal(desired, &want); err != nil {
		return false, errors.Wrap(err, "cannot decode desired dashboard config")
	}
	if err := json.Unmarshal(observed, &got); err != nil {
		return false, errors.Wrap(err, "cannot decode observed dashboard config")
	}
	return ha.ValuesEqual(want, got), nil
}

func iconDrift(observed, desired *string) bool {
	if desired == nil {
		return false
	}
	if *desired == "" {
		return observed != nil && *observed != ""
	}
	return observed == nil || *observed != *desired
}

func metadataDrift(entry *ha.DashboardEntry, p v1alpha1.DashboardParameters) bool {
	if entry.Title != p.Title {
		return true
	}
	if iconDrift(entry.Icon, p.Icon) {
		return true
	}
	if p.ShowInSidebar != nil && entry.ShowInSidebar != *p.ShowInSidebar {
		return true
	}
	if p.RequireAdmin != nil && entry.RequireAdmin != *p.RequireAdmin {
		return true
	}
	return false
}

func iconUpdate(desired *string) *ha.OptionalString {
	if desired == nil {
		return nil
	}
	if *desired == "" {
		return &ha.OptionalString{}
	}
	v := *desired
	return &ha.OptionalString{Value: &v}
}

func fillObservation(cr *v1alpha1.Dashboard, entry *ha.DashboardEntry, configPresent bool) {
	cr.Status.AtProvider = v1alpha1.DashboardObservation{
		ID:            entry.ID,
		URLPath:       entry.URLPath,
		Title:         entry.Title,
		Icon:          copyStringPtr(entry.Icon),
		Mode:          entry.Mode,
		ShowInSidebar: entry.ShowInSidebar,
		RequireAdmin:  entry.RequireAdmin,
		ConfigPresent: configPresent,
	}
}

// storageDashboard finds a dashboard by url_path and rejects YAML-mode
// dashboards (which cannot be managed or targeted).
func (e *external) storageDashboard(ctx context.Context, urlPath string) (*ha.DashboardEntry, bool, error) {
	list, err := e.client.ListDashboards(ctx)
	if err != nil {
		return nil, false, errors.Wrap(err, "cannot list dashboards")
	}
	for i := range list {
		d := &list[i]
		path := d.URLPath
		if path == "" {
			path = d.ID
		}
		if path != urlPath {
			continue
		}
		if d.Mode != ha.LovelaceModeStorage {
			return nil, true, errors.Errorf("dashboard %q is mode %q; only storage-mode dashboards can be managed (YAML dashboards are read-only)", urlPath, d.Mode)
		}
		return d, true, nil
	}
	return nil, false, nil
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Dashboard)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotDashboard)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	desiredCfg, err := desiredConfig(cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create creates the dashboard and sets external-name.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != cr.Spec.ForProvider.URLPath {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal spec.forProvider.urlPath %q; urlPath is immutable", extName, cr.Spec.ForProvider.URLPath)
	}

	entry, found, err := e.storageDashboard(ctx, extName)
	if err != nil {
		if !found {
			return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe dashboard")
		}
		// YAML dashboard: refuse rather than target it.
		return managed.ExternalObservation{}, err
	}
	if !found {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	observedCfg, cfgFound, err := e.client.GetDashboardConfig(ctx, extName)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe dashboard config")
	}
	drift := metadataDrift(entry, cr.Spec.ForProvider)
	if desiredCfg != nil {
		if !cfgFound {
			drift = true
		} else {
			equal, err := configsEqual(desiredCfg, observedCfg)
			if err != nil {
				return managed.ExternalObservation{}, err
			}
			if !equal {
				drift = true
			}
		}
	}
	fillObservation(cr, entry, cfgFound)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: !drift,
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Dashboard)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotDashboard)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	desiredCfg, err := desiredConfig(cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	p := cr.Spec.ForProvider
	if !strings.Contains(p.URLPath, "-") {
		return managed.ExternalCreation{}, errors.Errorf("spec.forProvider.urlPath %q must contain a hyphen (-): Home Assistant requires a hyphen when creating a storage dashboard unless allow_single_word is used (not supported here; existing single-word dashboards can be adopted via external-name)", p.URLPath)
	}
	cr.Status.SetConditions(xpv1.Creating())

	fields := ha.DashboardFields{
		URLPath:       p.URLPath,
		Title:         p.Title,
		ShowInSidebar: copyBoolPtr(p.ShowInSidebar),
		RequireAdmin:  copyBoolPtr(p.RequireAdmin),
	}
	if p.Icon != nil && *p.Icon != "" {
		fields.Icon = copyStringPtr(p.Icon)
	}
	entry, err := e.client.CreateDashboard(ctx, fields)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create dashboard")
	}
	if entry == nil {
		entry = &ha.DashboardEntry{}
	}
	// Persist external-name immediately so a config save failure cannot create
	// a duplicate dashboard on retry.
	meta.SetExternalName(cr, p.URLPath)
	if entry.URLPath == "" {
		entry.URLPath = p.URLPath
	}
	if entry.ID == "" {
		entry.ID = entry.URLPath
	}
	if entry.Title == "" {
		entry.Title = p.Title
	}
	if entry.Mode == "" {
		entry.Mode = ha.LovelaceModeStorage
	}
	fillObservation(cr, entry, false)

	if desiredCfg != nil {
		if err := e.client.SaveDashboardConfig(ctx, p.URLPath, desiredCfg); err != nil {
			return managed.ExternalCreation{}, errors.Wrap(err, "dashboard created but cannot save dashboard config")
		}
		cr.Status.AtProvider.ConfigPresent = true
	}
	return managed.ExternalCreation{}, nil
}

func copyBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Dashboard)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotDashboard)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	desiredCfg, err := desiredConfig(cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Dashboard has no external-name")
	}
	if extName != cr.Spec.ForProvider.URLPath {
		return managed.ExternalUpdate{}, errors.Errorf("external-name %q must equal spec.forProvider.urlPath %q; urlPath is immutable", extName, cr.Spec.ForProvider.URLPath)
	}
	if _, found, err := e.storageDashboard(ctx, extName); err != nil {
		if !found {
			return managed.ExternalUpdate{}, errors.Wrap(err, "cannot inspect dashboard before update")
		}
		return managed.ExternalUpdate{}, err
	} else if !found {
		return managed.ExternalUpdate{}, errors.Errorf("dashboard %q does not exist", extName)
	}

	p := cr.Spec.ForProvider
	updated, err := e.client.UpdateDashboard(ctx, extName, ha.DashboardUpdate{
		Title:         p.Title,
		Icon:          iconUpdate(p.Icon),
		ShowInSidebar: copyBoolPtr(p.ShowInSidebar),
		RequireAdmin:  copyBoolPtr(p.RequireAdmin),
	})
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update dashboard")
	}
	if updated == nil {
		updated = &ha.DashboardEntry{}
	}
	if updated.ID == "" {
		updated.ID = extName
	}
	if updated.URLPath == "" {
		updated.URLPath = extName
	}
	if updated.Title == "" {
		updated.Title = p.Title
	}
	if updated.Mode == "" {
		updated.Mode = ha.LovelaceModeStorage
	}
	if desiredCfg != nil {
		if err := e.client.SaveDashboardConfig(ctx, extName, desiredCfg); err != nil {
			return managed.ExternalUpdate{}, errors.Wrap(err, "cannot save dashboard config")
		}
	}
	configPresent := cr.Status.AtProvider.ConfigPresent || desiredCfg != nil
	fillObservation(cr, updated, configPresent)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Dashboard)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotDashboard)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	// Refuse to target a YAML dashboard if one happens to share this url_path.
	entry, found, err := e.storageDashboard(ctx, extName)
	if err != nil {
		if !found {
			return managed.ExternalDelete{}, errors.Wrap(err, "cannot inspect dashboard before delete")
		}
		return managed.ExternalDelete{}, err
	}
	if !found {
		// Dashboard is already gone (or was never in the collection).
		return managed.ExternalDelete{}, nil
	}
	_ = entry
	// Deleting the dashboard removes its stored Lovelace config as part of
	// Home Assistant's dashboard collection change listener.
	if err := e.client.DeleteDashboard(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete dashboard")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
