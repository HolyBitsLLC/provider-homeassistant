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

package label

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
	errNotLabel            = "managed resource is not a Label custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the Label controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Label controller"))
		}
	}, v1alpha1.LabelGroupVersionKind)
	return nil
}

// Setup wires the Label controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.LabelGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated label_id, set on Create.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.LabelList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Label")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.LabelGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Label{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Label)
	if !ok {
		return nil, errors.New(errNotLabel)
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

// LabelClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type LabelClient interface {
	ListLabels(ctx context.Context) ([]ha.LabelEntry, error)
	CreateLabel(ctx context.Context, fields ha.LabelFields) (*ha.LabelEntry, error)
	UpdateLabel(ctx context.Context, labelID string, fields ha.LabelFields) (*ha.LabelEntry, error)
	DeleteLabel(ctx context.Context, labelID string) error
}

type external struct {
	client LabelClient
}

func desiredFields(cr *v1alpha1.Label) ha.LabelFields {
	p := cr.Spec.ForProvider
	return ha.LabelFields{Name: p.Name, Color: p.Color, Description: p.Description, Icon: p.Icon}
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func sameOptString(a, b *string) bool {
	return ha.StringPtrValue(a, "") == ha.StringPtrValue(b, "")
}

func labelMatches(l *ha.LabelEntry, fields ha.LabelFields) bool {
	return l.Name == fields.Name &&
		sameOptString(l.Color, fields.Color) &&
		sameOptString(l.Description, fields.Description) &&
		sameOptString(l.Icon, fields.Icon)
}

func setObservation(cr *v1alpha1.Label, l *ha.LabelEntry) {
	cr.Status.AtProvider = v1alpha1.LabelObservation{
		LabelID:     l.LabelID,
		Name:        l.Name,
		Color:       copyStringPtr(l.Color),
		Description: copyStringPtr(l.Description),
		Icon:        copyStringPtr(l.Icon),
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Label)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotLabel)
	}
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.name is required")
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	labels, err := e.client.ListLabels(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe labels")
	}
	for i := range labels {
		if labels[i].LabelID != extName {
			continue
		}
		setObservation(cr, &labels[i])
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: labelMatches(&labels[i], desiredFields(cr)),
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Label)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotLabel)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return managed.ExternalCreation{}, errors.New("spec.forProvider.name is required")
	}
	l, err := e.client.CreateLabel(ctx, desiredFields(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create label")
	}
	if l == nil || l.LabelID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create label: Home Assistant returned no label_id")
	}
	meta.SetExternalName(cr, l.LabelID)
	if l.Name == "" {
		l.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, l)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Label)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotLabel)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Label has no external-name")
	}
	l, err := e.client.UpdateLabel(ctx, extName, desiredFields(cr))
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update label")
	}
	if l == nil || l.LabelID == "" {
		fields := desiredFields(cr)
		l = &ha.LabelEntry{
			LabelID: extName, Name: fields.Name, Color: fields.Color,
			Description: fields.Description, Icon: fields.Icon,
		}
	}
	setObservation(cr, l)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Label)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotLabel)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteLabel(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete label")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
