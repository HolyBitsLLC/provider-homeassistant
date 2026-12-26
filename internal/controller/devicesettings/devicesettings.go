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

package devicesettings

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
	errNotDeviceSettings   = "managed resource is not a DeviceSettings custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the DeviceSettings controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup DeviceSettings controller"))
		}
	}, v1alpha1.DeviceSettingsGroupVersionKind)
	return nil
}

// Setup wires the DeviceSettings controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.DeviceSettingsGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is spec.forProvider.deviceId, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.DeviceSettingsList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for DeviceSettings")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.DeviceSettingsGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.DeviceSettings{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.DeviceSettings)
	if !ok {
		return nil, errors.New(errNotDeviceSettings)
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

// DeviceSettingsClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type DeviceSettingsClient interface {
	ListDevices(ctx context.Context) ([]ha.DeviceEntry, error)
	UpdateDevice(ctx context.Context, deviceID string, update ha.DeviceUpdate) (*ha.DeviceEntry, error)
}

type external struct {
	client DeviceSettingsClient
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

func buildUpdate(p v1alpha1.DeviceSettingsParameters) ha.DeviceUpdate {
	var upd ha.DeviceUpdate
	if p.NameByUser != nil {
		upd.NameByUser = optionalStringUpdate(p.NameByUser)
	}
	if p.AreaID != nil {
		upd.AreaID = optionalStringUpdate(p.AreaID)
	}
	if p.Labels != nil {
		l := append([]string(nil), p.Labels...)
		upd.Labels = &l
	}
	if p.Disabled != nil {
		v := *p.Disabled
		upd.Disabled = &v
	}
	return upd
}

func hasUpdate(upd ha.DeviceUpdate) bool {
	return upd.NameByUser != nil || upd.AreaID != nil || upd.Labels != nil || upd.Disabled != nil
}

func needsUpdate(entry *ha.DeviceEntry, p v1alpha1.DeviceSettingsParameters) bool {
	if p.NameByUser != nil && !optionalStringEqual(entry.NameByUser, p.NameByUser) {
		return true
	}
	if p.AreaID != nil && !optionalStringEqual(entry.AreaID, p.AreaID) {
		return true
	}
	if p.Labels != nil && !ha.StringSetEqual(entry.Labels, p.Labels) {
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

func fillObservation(cr *v1alpha1.DeviceSettings, entry *ha.DeviceEntry) {
	disabled := entry.DisabledBy != nil
	cr.Status.AtProvider = v1alpha1.DeviceSettingsObservation{
		DeviceID:   entry.ID,
		Name:       entry.Name,
		NameByUser: copyStringPtr(entry.NameByUser),
		AreaID:     copyStringPtr(entry.AreaID),
		Labels:     append([]string(nil), entry.Labels...),
		Disabled:   &disabled,
	}
}

func (e *external) getDevice(ctx context.Context, deviceID string) (*ha.DeviceEntry, error) {
	devices, err := e.client.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	for i := range devices {
		if devices[i].ID == deviceID {
			d := devices[i]
			return &d, nil
		}
	}
	return nil, nil
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.DeviceSettings)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotDeviceSettings)
	}
	if meta.WasDeleted(cr) {
		// Delete is a no-op; never block finalizer removal if the device or
		// spec changed before deletion.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.DeviceID) == "" {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.deviceId is required")
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if extName != p.DeviceID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal spec.forProvider.deviceId %q; deviceId is immutable", extName, p.DeviceID)
	}

	entry, err := e.getDevice(ctx, p.DeviceID)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe Home Assistant devices")
	}
	if entry == nil {
		return managed.ExternalObservation{}, errors.Errorf("device %q does not exist in the Home Assistant device registry; DeviceSettings can only manage existing devices", p.DeviceID)
	}
	fillObservation(cr, entry)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: !needsUpdate(entry, p),
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.DeviceSettings)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotDeviceSettings)
	}
	cr.Status.SetConditions(xpv1.Creating())
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.DeviceID) == "" {
		return managed.ExternalCreation{}, errors.New("spec.forProvider.deviceId is required")
	}
	entry, err := e.getDevice(ctx, p.DeviceID)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot adopt Home Assistant device")
	}
	if entry == nil {
		return managed.ExternalCreation{}, errors.Errorf("device %q does not exist in the Home Assistant device registry; DeviceSettings cannot create devices", p.DeviceID)
	}
	meta.SetExternalName(cr, p.DeviceID)
	fillObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.DeviceSettings)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotDeviceSettings)
	}
	p := cr.Spec.ForProvider
	upd := buildUpdate(p)
	if !hasUpdate(upd) {
		return managed.ExternalUpdate{}, nil
	}
	entry, err := e.client.UpdateDevice(ctx, p.DeviceID, upd)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update Home Assistant device")
	}
	fillObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.DeviceSettings)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotDeviceSettings)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	// Devices are integration-owned; deleting DeviceSettings leaves the device
	// and its current overrides unchanged.
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
