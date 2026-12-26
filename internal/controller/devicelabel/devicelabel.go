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

package devicelabel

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
	errNotDeviceLabel      = "managed resource is not a DeviceLabel custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the DeviceLabel controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup DeviceLabel controller"))
		}
	}, v1alpha1.DeviceLabelGroupVersionKind)
	return nil
}

// Setup wires the DeviceLabel controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.DeviceLabelGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is <deviceId>/<labelId>, set on Create/adoption.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.DeviceLabelList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for DeviceLabel")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.DeviceLabelGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.DeviceLabel{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.DeviceLabel)
	if !ok {
		return nil, errors.New(errNotDeviceLabel)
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

// DeviceLabelClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type DeviceLabelClient interface {
	GetDevice(ctx context.Context, deviceID string) (*ha.DeviceEntry, bool, error)
	UpdateDevice(ctx context.Context, deviceID string, update ha.DeviceUpdate) (*ha.DeviceEntry, error)
}

type external struct {
	client DeviceLabelClient
}

// ExternalName returns the canonical external-name <deviceId>/<labelId>.
func ExternalName(deviceID, labelID string) string {
	return deviceID + "/" + labelID
}

// ParseExternalName splits a DeviceLabel external-name into device_id and
// label_id. Both parts must be non-empty and neither may contain a slash.
func ParseExternalName(extName string) (deviceID, labelID string, err error) {
	deviceID, labelID, ok := strings.Cut(extName, "/")
	if !ok || deviceID == "" || labelID == "" || strings.Contains(labelID, "/") {
		return "", "", errors.Errorf("invalid DeviceLabel external-name %q; expected <deviceId>/<labelId>", extName)
	}
	return deviceID, labelID, nil
}

func validateSpec(cr *v1alpha1.DeviceLabel) error {
	if strings.TrimSpace(cr.Spec.ForProvider.DeviceID) == "" {
		return errors.New("spec.forProvider.deviceId is required")
	}
	if strings.TrimSpace(cr.Spec.ForProvider.LabelID) == "" {
		return errors.New("spec.forProvider.labelId is required")
	}
	return nil
}

func setObservation(cr *v1alpha1.DeviceLabel, deviceID, labelID string, labels []string) {
	cr.Status.AtProvider = v1alpha1.DeviceLabelObservation{
		DeviceID: deviceID,
		LabelID:  labelID,
		Labels:   append([]string(nil), labels...),
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.DeviceLabel)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotDeviceLabel)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	deviceID, labelID, err := ParseExternalName(extName)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	if deviceID != cr.Spec.ForProvider.DeviceID || labelID != cr.Spec.ForProvider.LabelID {
		return managed.ExternalObservation{}, errors.Errorf("external-name %q must equal %q; deviceId and labelId are immutable", extName, ExternalName(cr.Spec.ForProvider.DeviceID, cr.Spec.ForProvider.LabelID))
	}

	device, found, err := e.client.GetDevice(ctx, deviceID)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe device for DeviceLabel")
	}
	if !found || device == nil {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	setObservation(cr, deviceID, labelID, device.Labels)
	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: slices.Contains(device.Labels, labelID),
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.DeviceLabel)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotDeviceLabel)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	cr.Status.SetConditions(xpv1.Creating())
	deviceID := cr.Spec.ForProvider.DeviceID
	labelID := cr.Spec.ForProvider.LabelID

	device, found, err := e.client.GetDevice(ctx, deviceID)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot read device for DeviceLabel")
	}
	if !found || device == nil {
		return managed.ExternalCreation{}, errors.Errorf("device %q does not exist; DeviceLabel only labels an existing device", deviceID)
	}
	labels := append([]string(nil), device.Labels...)
	if !slices.Contains(labels, labelID) {
		labels = ha.AddLabel(labels, labelID)
		updated, err := e.client.UpdateDevice(ctx, deviceID, ha.DeviceUpdate{Labels: &labels})
		if err != nil {
			return managed.ExternalCreation{}, errors.Wrapf(err, "cannot add label %q to device %q", labelID, deviceID)
		}
		if updated != nil {
			if updated.Labels != nil {
				labels = append([]string(nil), updated.Labels...)
			}
			if !slices.Contains(updated.Labels, labelID) {
				return managed.ExternalCreation{}, errors.Errorf("Home Assistant did not retain label %q on device %q; verify the label exists in the label registry", labelID, deviceID)
			}
		}
	}
	meta.SetExternalName(cr, ExternalName(deviceID, labelID))
	setObservation(cr, deviceID, labelID, labels)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.DeviceLabel)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotDeviceLabel)
	}
	if err := validateSpec(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("DeviceLabel has no external-name")
	}
	deviceID, labelID, err := ParseExternalName(extName)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	if deviceID != cr.Spec.ForProvider.DeviceID || labelID != cr.Spec.ForProvider.LabelID {
		return managed.ExternalUpdate{}, errors.Errorf("external-name %q must equal %q; deviceId and labelId are immutable", extName, ExternalName(cr.Spec.ForProvider.DeviceID, cr.Spec.ForProvider.LabelID))
	}
	device, found, err := e.client.GetDevice(ctx, deviceID)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot read device for DeviceLabel")
	}
	if !found || device == nil {
		return managed.ExternalUpdate{}, errors.Errorf("device %q does not exist", deviceID)
	}
	labels := append([]string(nil), device.Labels...)
	if !slices.Contains(labels, labelID) {
		labels = ha.AddLabel(labels, labelID)
		updated, err := e.client.UpdateDevice(ctx, deviceID, ha.DeviceUpdate{Labels: &labels})
		if err != nil {
			return managed.ExternalUpdate{}, errors.Wrapf(err, "cannot add label %q to device %q", labelID, deviceID)
		}
		if updated != nil {
			if updated.Labels != nil {
				labels = append([]string(nil), updated.Labels...)
			}
			if !slices.Contains(updated.Labels, labelID) {
				return managed.ExternalUpdate{}, errors.Errorf("Home Assistant did not retain label %q on device %q; verify the label exists in the label registry", labelID, deviceID)
			}
		}
	}
	setObservation(cr, deviceID, labelID, labels)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.DeviceLabel)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotDeviceLabel)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	deviceID, labelID, err := ParseExternalName(extName)
	if err != nil {
		return managed.ExternalDelete{}, err
	}
	device, found, err := e.client.GetDevice(ctx, deviceID)
	if err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot read device for DeviceLabel deletion")
	}
	if !found || device == nil || !slices.Contains(device.Labels, labelID) {
		return managed.ExternalDelete{}, nil
	}
	labels := ha.RemoveLabel(device.Labels, labelID)
	if _, err := e.client.UpdateDevice(ctx, deviceID, ha.DeviceUpdate{Labels: &labels}); err != nil {
		return managed.ExternalDelete{}, errors.Wrapf(err, "cannot remove label %q from device %q", labelID, deviceID)
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
