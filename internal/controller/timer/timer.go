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

package timer

import (
	"context"
	"strconv"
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
	errNotTimer            = "managed resource is not a Timer custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the Timer controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Timer controller"))
		}
	}, v1alpha1.TimerGroupVersionKind)
	return nil
}

// Setup wires the Timer controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.TimerGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated timer_id, set on
		// Create; it is never defaulted to metadata.name.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.TimerList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Timer")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.TimerGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Timer{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Timer)
	if !ok {
		return nil, errors.New(errNotTimer)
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

// TimerClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type TimerClient interface {
	ListTimers(ctx context.Context) ([]ha.TimerEntry, error)
	CreateTimer(ctx context.Context, fields ha.TimerFields) (*ha.TimerEntry, error)
	UpdateTimer(ctx context.Context, id string, fields ha.TimerFields) (*ha.TimerEntry, error)
	DeleteTimer(ctx context.Context, id string) error
}

type external struct {
	client TimerClient
}

func desiredFields(cr *v1alpha1.Timer) ha.TimerFields {
	p := cr.Spec.ForProvider
	return ha.TimerFields{Name: p.Name, Icon: p.Icon, Duration: p.Duration, Restore: p.Restore}
}

// parseTimePeriodSeconds parses Home Assistant time_period strings ("HH:MM",
// "HH:MM:SS", or "HH:MM:SS.F", with an optional sign).
func parseTimePeriodSeconds(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	sign := 1.0
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		sign = -1
		s = s[1:]
	}
	parts := strings.Split(s, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, false
	}
	hours, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || hours < 0 {
		return 0, false
	}
	minutes, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || minutes < 0 {
		return 0, false
	}
	seconds := 0.0
	if len(parts) == 3 {
		seconds, err = strconv.ParseFloat(parts[2], 64)
		if err != nil || seconds < 0 {
			return 0, false
		}
	}
	return sign * (float64(hours*3600+minutes*60) + seconds), true
}

func durationsEqual(desired, observed string) bool {
	ds, dok := parseTimePeriodSeconds(desired)
	os, ook := parseTimePeriodSeconds(observed)
	if dok && ook {
		// Home Assistant truncates fractional seconds when formatting the
		// stored duration as "H:MM:SS".
		return int64(ds) == int64(os)
	}
	return desired == observed
}

func validate(cr *v1alpha1.Timer) error {
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("spec.forProvider.name is required")
	}
	if p.Duration != nil {
		secs, ok := parseTimePeriodSeconds(*p.Duration)
		if !ok || secs < 0 {
			return errors.New("spec.forProvider.duration must be a non-negative time period such as \"00:05:00\"")
		}
	}
	return nil
}

func boolValue(p *bool, fallback bool) bool {
	if p == nil {
		return fallback
	}
	return *p
}

func strValue(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}

func matches(e *ha.TimerEntry, f ha.TimerFields) bool {
	return e.Name == f.Name &&
		ha.StringPtrEqual(e.Icon, f.Icon) &&
		durationsEqual(strValue(f.Duration, "0:00:00"), e.Duration) &&
		e.Restore == boolValue(f.Restore, false)
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func setObservation(cr *v1alpha1.Timer, e *ha.TimerEntry) {
	cr.Status.AtProvider = v1alpha1.TimerObservation{
		ID:       e.ID,
		Name:     e.Name,
		Icon:     copyStringPtr(e.Icon),
		Duration: e.Duration,
		Restore:  e.Restore,
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Timer)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotTimer)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	entries, err := e.client.ListTimers(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe timer helpers")
	}
	for i := range entries {
		if entries[i].ID != extName {
			continue
		}
		setObservation(cr, &entries[i])
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: matches(&entries[i], desiredFields(cr)),
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Timer)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotTimer)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := validate(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	entry, err := e.client.CreateTimer(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create timer helper")
	}
	if entry == nil || entry.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create timer helper: Home Assistant returned no id")
	}
	meta.SetExternalName(cr, entry.ID)
	if entry.Name == "" {
		entry.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Timer)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotTimer)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Timer has no external-name")
	}
	entry, err := e.client.UpdateTimer(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update timer helper")
	}
	if entry == nil || entry.ID == "" {
		f := desiredFields(cr)
		entry = &ha.TimerEntry{
			ID: extName, Name: f.Name, Icon: copyStringPtr(f.Icon),
			Duration: strValue(f.Duration, "0:00:00"), Restore: boolValue(f.Restore, false),
		}
	}
	setObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Timer)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotTimer)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteTimer(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete timer helper")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
