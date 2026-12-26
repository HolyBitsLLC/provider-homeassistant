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

package inputtext

import (
	"context"
	"strings"
	"unicode/utf8"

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
	errNotInputText        = "managed resource is not an InputText custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the InputText controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup InputText controller"))
		}
	}, v1alpha1.InputTextGroupVersionKind)
	return nil
}

// Setup wires the InputText controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.InputTextGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated input_text_id, set on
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.InputTextList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for InputText")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.InputTextGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.InputText{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.InputText)
	if !ok {
		return nil, errors.New(errNotInputText)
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

// InputTextClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type InputTextClient interface {
	ListInputTexts(ctx context.Context) ([]ha.InputTextEntry, error)
	CreateInputText(ctx context.Context, fields ha.InputTextFields) (*ha.InputTextEntry, error)
	UpdateInputText(ctx context.Context, id string, fields ha.InputTextFields) (*ha.InputTextEntry, error)
	DeleteInputText(ctx context.Context, id string) error
}

type external struct {
	client InputTextClient
}

func desiredFields(cr *v1alpha1.InputText) ha.InputTextFields {
	p := cr.Spec.ForProvider
	return ha.InputTextFields{
		Name: p.Name, Min: p.Min, Max: p.Max, Initial: p.Initial, Icon: p.Icon,
		UnitOfMeasurement: p.UnitOfMeasurement, Pattern: p.Pattern, Mode: p.Mode,
	}
}

func intValue(p *int, fallback int) int {
	if p == nil {
		return fallback
	}
	return *p
}

func int64Value(p *int64, fallback int64) int64 {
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

// validate intentionally never includes the initial value in errors.
func validate(cr *v1alpha1.InputText) error {
	p := cr.Spec.ForProvider
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("spec.forProvider.name is required")
	}
	if p.Min != nil && (*p.Min < 0 || *p.Min > 255) {
		return errors.New("spec.forProvider.min must be between 0 and 255")
	}
	if p.Max != nil && (*p.Max < 1 || *p.Max > 255) {
		return errors.New("spec.forProvider.max must be between 1 and 255")
	}
	minimum := int64(intValue(p.Min, 0))
	maximum := int64Value(p.Max, 100)
	if minimum > maximum {
		return errors.New("spec.forProvider.min must be less than or equal to spec.forProvider.max")
	}
	if p.Mode != nil && *p.Mode != "text" && *p.Mode != "password" {
		return errors.New("spec.forProvider.mode must be text or password")
	}
	initial := strValue(p.Initial, "")
	initialLen := int64(utf8.RuneCountInString(initial))
	if initialLen < minimum || initialLen > maximum {
		return errors.New("input_text initial value length is outside the configured min/max range")
	}
	return nil
}

func matches(e *ha.InputTextEntry, f ha.InputTextFields) bool {
	return e.Name == f.Name &&
		e.Min == intValue(f.Min, 0) &&
		e.Max == int64Value(f.Max, 100) &&
		e.Initial == strValue(f.Initial, "") &&
		ha.StringPtrEqual(e.Icon, f.Icon) &&
		ha.StringPtrEqual(e.UnitOfMeasurement, f.UnitOfMeasurement) &&
		ha.StringPtrEqual(e.Pattern, f.Pattern) &&
		e.Mode == strValue(f.Mode, "text")
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func setObservation(cr *v1alpha1.InputText, e *ha.InputTextEntry) {
	// Initial is deliberately not copied into status; it may contain a secret.
	cr.Status.AtProvider = v1alpha1.InputTextObservation{
		ID:                e.ID,
		Name:              e.Name,
		Min:               e.Min,
		Max:               e.Max,
		Icon:              copyStringPtr(e.Icon),
		UnitOfMeasurement: copyStringPtr(e.UnitOfMeasurement),
		Pattern:           copyStringPtr(e.Pattern),
		Mode:              e.Mode,
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.InputText)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotInputText)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	entries, err := e.client.ListInputTexts(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe input_text helpers")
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
	cr, ok := mg.(*v1alpha1.InputText)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotInputText)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := validate(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	entry, err := e.client.CreateInputText(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create input_text helper")
	}
	if entry == nil || entry.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create input_text helper: Home Assistant returned no id")
	}
	meta.SetExternalName(cr, entry.ID)
	if entry.Name == "" {
		entry.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.InputText)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotInputText)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("InputText has no external-name")
	}
	entry, err := e.client.UpdateInputText(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update input_text helper")
	}
	if entry == nil || entry.ID == "" {
		f := desiredFields(cr)
		entry = &ha.InputTextEntry{
			ID: extName, Name: f.Name, Min: intValue(f.Min, 0), Max: int64Value(f.Max, 100),
			Initial: strValue(f.Initial, ""), Icon: copyStringPtr(f.Icon),
			UnitOfMeasurement: copyStringPtr(f.UnitOfMeasurement), Pattern: copyStringPtr(f.Pattern),
			Mode: strValue(f.Mode, "text"),
		}
	}
	setObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.InputText)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotInputText)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteInputText(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete input_text helper")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
