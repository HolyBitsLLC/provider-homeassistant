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

package inputselect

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
	errNotInputSelect      = "managed resource is not an InputSelect custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the InputSelect controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup InputSelect controller"))
		}
	}, v1alpha1.InputSelectGroupVersionKind)
	return nil
}

// Setup wires the InputSelect controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.InputSelectGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated input_select_id, set
		// on Create; it is never defaulted to metadata.name.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.InputSelectList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for InputSelect")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.InputSelectGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.InputSelect{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.InputSelect)
	if !ok {
		return nil, errors.New(errNotInputSelect)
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

// InputSelectClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type InputSelectClient interface {
	ListInputSelects(ctx context.Context) ([]ha.InputSelectEntry, error)
	CreateInputSelect(ctx context.Context, fields ha.InputSelectFields) (*ha.InputSelectEntry, error)
	UpdateInputSelect(ctx context.Context, id string, fields ha.InputSelectFields) (*ha.InputSelectEntry, error)
	DeleteInputSelect(ctx context.Context, id string) error
}

type external struct {
	client InputSelectClient
}

func desiredFields(cr *v1alpha1.InputSelect) ha.InputSelectFields {
	p := cr.Spec.ForProvider
	return ha.InputSelectFields{Name: p.Name, Options: p.Options, Initial: p.Initial, Icon: p.Icon}
}

func validate(cr *v1alpha1.InputSelect) error {
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("spec.forProvider.name is required")
	}
	if len(p.Options) == 0 {
		return errors.New("spec.forProvider.options must not be empty")
	}
	seen := make(map[string]struct{}, len(p.Options))
	for _, o := range p.Options {
		if _, dup := seen[o]; dup {
			return errors.New("spec.forProvider.options must not contain duplicate values")
		}
		seen[o] = struct{}{}
	}
	if p.Initial != nil {
		if _, ok := seen[*p.Initial]; !ok {
			return errors.New("spec.forProvider.initial must be one of spec.forProvider.options")
		}
	}
	return nil
}

func matches(e *ha.InputSelectEntry, f ha.InputSelectFields) bool {
	return e.Name == f.Name &&
		ha.StringSliceEqual(e.Options, f.Options) &&
		ha.StringPtrEqual(e.Initial, f.Initial) &&
		ha.StringPtrEqual(e.Icon, f.Icon)
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyStrings(in []string) []string {
	if in == nil {
		return nil
	}
	return append([]string(nil), in...)
}

func setObservation(cr *v1alpha1.InputSelect, e *ha.InputSelectEntry) {
	cr.Status.AtProvider = v1alpha1.InputSelectObservation{
		ID:      e.ID,
		Name:    e.Name,
		Options: copyStrings(e.Options),
		Initial: copyStringPtr(e.Initial),
		Icon:    copyStringPtr(e.Icon),
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.InputSelect)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotInputSelect)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	entries, err := e.client.ListInputSelects(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe input_select helpers")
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
	cr, ok := mg.(*v1alpha1.InputSelect)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotInputSelect)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := validate(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	entry, err := e.client.CreateInputSelect(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create input_select helper")
	}
	if entry == nil || entry.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create input_select helper: Home Assistant returned no id")
	}
	meta.SetExternalName(cr, entry.ID)
	if entry.Name == "" {
		entry.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.InputSelect)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotInputSelect)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("InputSelect has no external-name")
	}
	entry, err := e.client.UpdateInputSelect(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update input_select helper")
	}
	if entry == nil || entry.ID == "" {
		f := desiredFields(cr)
		entry = &ha.InputSelectEntry{
			ID: extName, Name: f.Name, Options: copyStrings(f.Options),
			Initial: copyStringPtr(f.Initial), Icon: copyStringPtr(f.Icon),
		}
	}
	setObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.InputSelect)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotInputSelect)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteInputSelect(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete input_select helper")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
