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

package schedule

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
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
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/providerconfig"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

const (
	errNotSchedule         = "managed resource is not a Schedule custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the Schedule controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup Schedule controller"))
		}
	}, v1alpha1.ScheduleGroupVersionKind)
	return nil
}

// Setup wires the Schedule controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.ScheduleGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		// external-name is the Home Assistant-generated schedule_id, set on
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.ScheduleList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for Schedule")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.ScheduleGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Schedule{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.Schedule)
	if !ok {
		return nil, errors.New(errNotSchedule)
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

// ScheduleClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type ScheduleClient interface {
	ListSchedules(ctx context.Context) ([]ha.ScheduleEntry, error)
	CreateSchedule(ctx context.Context, fields ha.ScheduleFields) (*ha.ScheduleEntry, error)
	UpdateSchedule(ctx context.Context, id string, fields ha.ScheduleFields) (*ha.ScheduleEntry, error)
	DeleteSchedule(ctx context.Context, id string) error
}

type external struct {
	client ScheduleClient
}

type namedDay struct {
	name   string
	ranges []v1alpha1.ScheduleTimeRange
}

func parameterDays(p v1alpha1.ScheduleParameters) []namedDay {
	return []namedDay{
		{name: "monday", ranges: p.Monday},
		{name: "tuesday", ranges: p.Tuesday},
		{name: "wednesday", ranges: p.Wednesday},
		{name: "thursday", ranges: p.Thursday},
		{name: "friday", ranges: p.Friday},
		{name: "saturday", ranges: p.Saturday},
		{name: "sunday", ranges: p.Sunday},
	}
}

func toHARanges(in []v1alpha1.ScheduleTimeRange) ([]ha.ScheduleTimeRange, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]ha.ScheduleTimeRange, 0, len(in))
	for i, r := range in {
		hr := ha.ScheduleTimeRange{From: r.From, To: r.To}
		if len(r.Data) > 0 {
			hr.Data = make(map[string]any, len(r.Data))
			for k, raw := range r.Data {
				if len(raw.Raw) == 0 {
					return nil, fmt.Errorf("spec.forProvider day range %d data[%q] must be a string, boolean, or number", i, k)
				}
				var v any
				if err := json.Unmarshal(raw.Raw, &v); err != nil {
					return nil, fmt.Errorf("spec.forProvider day range %d data[%q] is invalid JSON", i, k)
				}
				switch v.(type) {
				case bool, string, float64:
					hr.Data[k] = v
				default:
					return nil, fmt.Errorf("spec.forProvider day range %d data[%q] must be a string, boolean, or number", i, k)
				}
			}
		}
		out = append(out, hr)
	}
	return out, nil
}

func desiredFields(cr *v1alpha1.Schedule) (ha.ScheduleFields, error) {
	p := cr.Spec.ForProvider
	days := [7][]ha.ScheduleTimeRange{}
	for i, d := range parameterDays(p) {
		converted, err := toHARanges(d.ranges)
		if err != nil {
			return ha.ScheduleFields{}, err
		}
		days[i] = converted
	}
	return ha.ScheduleFields{
		Name: p.Name, Icon: p.Icon,
		Monday: days[0], Tuesday: days[1], Wednesday: days[2], Thursday: days[3],
		Friday: days[4], Saturday: days[5], Sunday: days[6],
	}, nil
}

// scheduleTimeSeconds parses "HH:MM" or "HH:MM:SS" times used by schedules.
// "24:00:00" is accepted as the end-of-day boundary.
func scheduleTimeSeconds(s string) (int, bool) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, false
	}
	hours, err := strconv.Atoi(parts[0])
	if err != nil || hours < 0 {
		return 0, false
	}
	minutes, err := strconv.Atoi(parts[1])
	if err != nil || minutes < 0 || minutes > 59 {
		return 0, false
	}
	seconds := 0
	if len(parts) == 3 {
		seconds, err = strconv.Atoi(parts[2])
		if err != nil || seconds < 0 || seconds > 59 {
			return 0, false
		}
	}
	if hours > 24 || (hours == 24 && (minutes != 0 || seconds != 0)) {
		return 0, false
	}
	return hours*3600 + minutes*60 + seconds, true
}

func validateDay(name string, ranges []v1alpha1.ScheduleTimeRange) error {
	type parsedRange struct {
		from int
		to   int
	}
	parsed := make([]parsedRange, 0, len(ranges))
	for i, r := range ranges {
		from, ok := scheduleTimeSeconds(r.From)
		if !ok {
			return fmt.Errorf("spec.forProvider.%s[%d].from is not a valid time such as \"08:00:00\"", name, i)
		}
		to, ok := scheduleTimeSeconds(r.To)
		if !ok {
			return fmt.Errorf("spec.forProvider.%s[%d].to is not a valid time such as \"12:00:00\"", name, i)
		}
		if from >= to {
			return fmt.Errorf("spec.forProvider.%s[%d].from must be earlier than to", name, i)
		}
		if from >= 24*3600 {
			return fmt.Errorf("spec.forProvider.%s[%d].from must be earlier than 24:00:00", name, i)
		}
		parsed = append(parsed, parsedRange{from: from, to: to})
	}
	sort.Slice(parsed, func(i, j int) bool { return parsed[i].from < parsed[j].from })
	for i := 1; i < len(parsed); i++ {
		if parsed[i].from < parsed[i-1].to {
			return fmt.Errorf("spec.forProvider.%s has overlapping time ranges", name)
		}
	}
	return nil
}

func validate(cr *v1alpha1.Schedule) error {
	if strings.TrimSpace(cr.Spec.ForProvider.Name) == "" {
		return errors.New("spec.forProvider.name is required")
	}
	for _, d := range parameterDays(cr.Spec.ForProvider) {
		if err := validateDay(d.name, d.ranges); err != nil {
			return err
		}
	}
	_, err := desiredFields(cr)
	return err
}

func scheduleTimesEqual(a, b string) bool {
	as, aok := scheduleTimeSeconds(a)
	bs, bok := scheduleTimeSeconds(b)
	if aok && bok {
		return as == bs
	}
	return a == b
}

func scheduleRangeEqual(a, b ha.ScheduleTimeRange) bool {
	if !scheduleTimesEqual(a.From, b.From) || !scheduleTimesEqual(a.To, b.To) {
		return false
	}
	if len(a.Data) == 0 && len(b.Data) == 0 {
		return true
	}
	if len(a.Data) != len(b.Data) {
		return false
	}
	for k, av := range a.Data {
		bv, ok := b.Data[k]
		if !ok || !ha.ValuesEqual(av, bv) {
			return false
		}
	}
	return true
}

func scheduleDayEqual(desired, observed []ha.ScheduleTimeRange) bool {
	if len(desired) != len(observed) {
		return false
	}
	sorted := func(in []ha.ScheduleTimeRange) []ha.ScheduleTimeRange {
		out := append([]ha.ScheduleTimeRange(nil), in...)
		sort.SliceStable(out, func(i, j int) bool {
			si, oki := scheduleTimeSeconds(out[i].From)
			sj, okj := scheduleTimeSeconds(out[j].From)
			if oki && okj && si != sj {
				return si < sj
			}
			return out[i].From < out[j].From
		})
		return out
	}
	d, o := sorted(desired), sorted(observed)
	for i := range d {
		if !scheduleRangeEqual(d[i], o[i]) {
			return false
		}
	}
	return true
}

func matches(e *ha.ScheduleEntry, f ha.ScheduleFields) bool {
	return e.Name == f.Name &&
		ha.StringPtrEqual(e.Icon, f.Icon) &&
		scheduleDayEqual(f.Monday, e.Monday) &&
		scheduleDayEqual(f.Tuesday, e.Tuesday) &&
		scheduleDayEqual(f.Wednesday, e.Wednesday) &&
		scheduleDayEqual(f.Thursday, e.Thursday) &&
		scheduleDayEqual(f.Friday, e.Friday) &&
		scheduleDayEqual(f.Saturday, e.Saturday) &&
		scheduleDayEqual(f.Sunday, e.Sunday)
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyHARanges(in []ha.ScheduleTimeRange) []ha.ScheduleTimeRange {
	if len(in) == 0 {
		return nil
	}
	out := make([]ha.ScheduleTimeRange, len(in))
	for i, r := range in {
		cp := ha.ScheduleTimeRange{From: r.From, To: r.To}
		if len(r.Data) > 0 {
			cp.Data = make(map[string]any, len(r.Data))
			for k, v := range r.Data {
				cp.Data[k] = v
			}
		}
		out[i] = cp
	}
	return out
}

func toAPIRanges(in []ha.ScheduleTimeRange) []v1alpha1.ScheduleTimeRange {
	if len(in) == 0 {
		return nil
	}
	out := make([]v1alpha1.ScheduleTimeRange, 0, len(in))
	for _, r := range in {
		ar := v1alpha1.ScheduleTimeRange{From: r.From, To: r.To}
		if len(r.Data) > 0 {
			ar.Data = make(map[string]apiextensionsv1.JSON, len(r.Data))
			for k, v := range r.Data {
				b, err := json.Marshal(v)
				if err != nil {
					continue
				}
				ar.Data[k] = apiextensionsv1.JSON{Raw: b}
			}
		}
		out = append(out, ar)
	}
	return out
}

func setObservation(cr *v1alpha1.Schedule, e *ha.ScheduleEntry) {
	cr.Status.AtProvider = v1alpha1.ScheduleObservation{
		ID:        e.ID,
		Name:      e.Name,
		Icon:      copyStringPtr(e.Icon),
		Monday:    toAPIRanges(e.Monday),
		Tuesday:   toAPIRanges(e.Tuesday),
		Wednesday: toAPIRanges(e.Wednesday),
		Thursday:  toAPIRanges(e.Thursday),
		Friday:    toAPIRanges(e.Friday),
		Saturday:  toAPIRanges(e.Saturday),
		Sunday:    toAPIRanges(e.Sunday),
	}
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Schedule)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotSchedule)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalObservation{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	fields, err := desiredFields(cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}

	entries, err := e.client.ListSchedules(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe schedule helpers")
	}
	for i := range entries {
		if entries[i].ID != extName {
			continue
		}
		setObservation(cr, &entries[i])
		cr.Status.SetConditions(xpv1.Available())
		return managed.ExternalObservation{
			ResourceExists:   true,
			ResourceUpToDate: matches(&entries[i], fields),
		}, nil
	}
	return managed.ExternalObservation{ResourceExists: false}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Schedule)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotSchedule)
	}
	cr.Status.SetConditions(xpv1.Creating())
	if err := validate(cr); err != nil {
		return managed.ExternalCreation{}, err
	}
	fields, err := desiredFields(cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	entry, err := e.client.CreateSchedule(ctx, fields)
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create schedule helper")
	}
	if entry == nil || entry.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create schedule helper: Home Assistant returned no id")
	}
	meta.SetExternalName(cr, entry.ID)
	if entry.Name == "" {
		entry.Name = cr.Spec.ForProvider.Name
	}
	setObservation(cr, entry)
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Schedule)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotSchedule)
	}
	if err := validate(cr); err != nil {
		return managed.ExternalUpdate{}, err
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("Schedule has no external-name")
	}
	fields, err := desiredFields(cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	entry, err := e.client.UpdateSchedule(ctx, extName, fields)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update schedule helper")
	}
	if entry == nil || entry.ID == "" {
		entry = &ha.ScheduleEntry{
			ID: extName, Name: fields.Name, Icon: copyStringPtr(fields.Icon),
			Monday: copyHARanges(fields.Monday), Tuesday: copyHARanges(fields.Tuesday),
			Wednesday: copyHARanges(fields.Wednesday), Thursday: copyHARanges(fields.Thursday),
			Friday: copyHARanges(fields.Friday), Saturday: copyHARanges(fields.Saturday),
			Sunday: copyHARanges(fields.Sunday),
		}
	}
	setObservation(cr, entry)
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Schedule)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotSchedule)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteSchedule(ctx, extName); err != nil {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete schedule helper")
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
