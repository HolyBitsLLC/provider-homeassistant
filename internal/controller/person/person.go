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

package person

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
	errNotPerson           = "managed resource is not a Person custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the Person controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Person controller"))
		}
	}, v1alpha1.PersonGroupVersionKind)
	return nil
}

// Setup wires the Person controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.PersonGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated person id, set on Create.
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.PersonList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Person")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.PersonGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Person{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Person)
	if !ok {
		return nil, errors.New(errNotPerson)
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

// PersonClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type PersonClient interface {
	ListPersons(ctx context.Context) (*ha.PersonList, error)
	CreatePerson(ctx context.Context, fields ha.PersonFields) (*ha.PersonEntry, error)
	UpdatePerson(ctx context.Context, personID string, fields ha.PersonFields) (*ha.PersonEntry, error)
	DeletePerson(ctx context.Context, personID string) error
}

type external struct {
	client PersonClient
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// desiredUserID treats omitted and empty userId as "no linked user".
func desiredUserID(cr *v1alpha1.Person) *string {
	p := cr.Spec.ForProvider.UserID
	if p == nil || *p == "" {
		return nil
	}
	v := *p
	return &v
}

func desiredFields(cr *v1alpha1.Person) ha.PersonFields {
	trackers := append([]string(nil), cr.Spec.ForProvider.DeviceTrackers...)
	if trackers == nil {
		trackers = []string{}
	}
	return ha.PersonFields{
		Name:           cr.Spec.ForProvider.Name,
		UserID:         desiredUserID(cr),
		DeviceTrackers: trackers,
	}
}

func userIDEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func fillObservation(cr *v1alpha1.Person, entry *ha.PersonEntry) {
	obs := v1alpha1.PersonObservation{
		ID:             entry.ID,
		Name:           entry.Name,
		UserID:         copyStringPtr(entry.UserID),
		DeviceTrackers: append([]string(nil), entry.DeviceTrackers...),
	}
	cr.Status.AtProvider = obs
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Person)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotPerson)
	}
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.name is required")
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		// Fresh resource: Create sets external-name to the generated person id.
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	list, err := e.client.ListPersons(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe persons")
	}
	for i := range list.Storage {
		if list.Storage[i].ID != extName {
			continue
		}
		entry := &list.Storage[i]
		fillObservation(cr, entry)
		desired := desiredFields(cr)
		drift := entry.Name != desired.Name ||
			!userIDEqual(entry.UserID, desired.UserID) ||
			!ha.StringSetEqual(entry.DeviceTrackers, desired.DeviceTrackers)
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: !drift,
		}, nil
	}
	for i := range list.Config {
		if list.Config[i].ID == extName {
			return managed.ExternalObservation{}, errors.Errorf("person %q is defined in Home Assistant YAML configuration and is read-only; only storage persons can be managed", extName)
		}
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Person)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotPerson)
	}
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return managed.ExternalCreation{}, errors.New("spec.forProvider.name is required")
	}
	cr.Status.SetConditions(xpv1.Creating())
	fields := desiredFields(cr)
	entry, err := e.client.CreatePerson(ctx, fields)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create person")
	}
	if entry == nil || entry.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create person: Home Assistant returned no person id")
	}
	meta.SetExternalName(cr, entry.ID)
	if entry.Name == "" {
		entry.Name = fields.Name
	}
	if entry.UserID == nil && fields.UserID != nil {
		entry.UserID = copyStringPtr(fields.UserID)
	}
	if entry.DeviceTrackers == nil {
		entry.DeviceTrackers = append([]string(nil), fields.DeviceTrackers...)
	}
	fillObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Person)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotPerson)
	}
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return managed.ExternalUpdate{}, errors.New("spec.forProvider.name is required")
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Person has no external-name")
	}
	fields := desiredFields(cr)
	entry, err := e.client.UpdatePerson(ctx, extName, fields)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update person")
	}
	if entry == nil {
		entry = &ha.PersonEntry{}
	}
	entry.ID = extName
	if entry.Name == "" {
		entry.Name = fields.Name
	}
	if entry.UserID == nil && fields.UserID != nil {
		entry.UserID = copyStringPtr(fields.UserID)
	}
	if entry.DeviceTrackers == nil {
		entry.DeviceTrackers = append([]string(nil), fields.DeviceTrackers...)
	}
	fillObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Person)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotPerson)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeletePerson(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete person")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
