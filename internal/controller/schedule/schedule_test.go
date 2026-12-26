package schedule

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeClient struct {
	entries   []ha.ScheduleEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.ScheduleFields
	updated   []ha.ScheduleFields
	deleted   []string
}

func formatTime(seconds int) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
}

func normalizeRanges(in []ha.ScheduleTimeRange) []ha.ScheduleTimeRange {
	out := make([]ha.ScheduleTimeRange, 0, len(in))
	for _, r := range in {
		from, fok := scheduleTimeSeconds(r.From)
		to, tok := scheduleTimeSeconds(r.To)
		cp := ha.ScheduleTimeRange{From: r.From, To: r.To, Data: r.Data}
		if fok {
			cp.From = formatTime(from)
		}
		if tok {
			cp.To = formatTime(to)
		}
		out = append(out, cp)
	}
	// HA's validation sorts ranges by from.
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			si, _ := scheduleTimeSeconds(out[i].From)
			sj, _ := scheduleTimeSeconds(out[j].From)
			if sj < si {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func entryFromFields(id string, f ha.ScheduleFields) ha.ScheduleEntry {
	icon := f.Icon
	return ha.ScheduleEntry{
		ID: id, Name: f.Name, Icon: icon,
		Monday: normalizeRanges(f.Monday), Tuesday: normalizeRanges(f.Tuesday),
		Wednesday: normalizeRanges(f.Wednesday), Thursday: normalizeRanges(f.Thursday),
		Friday: normalizeRanges(f.Friday), Saturday: normalizeRanges(f.Saturday), Sunday: normalizeRanges(f.Sunday),
	}
}

func (f *fakeClient) ListSchedules(_ context.Context) ([]ha.ScheduleEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateSchedule(_ context.Context, fields ha.ScheduleFields) (*ha.ScheduleEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := entryFromFields(f.nextID, fields)
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateSchedule(_ context.Context, id string, fields ha.ScheduleFields) (*ha.ScheduleEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i] = entryFromFields(id, fields)
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteSchedule(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func strPtr(v string) *string               { return &v }
func rawJSON(v string) apiextensionsv1.JSON { return apiextensionsv1.JSON{Raw: []byte(v)} }

func TestScheduleLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "work"}
	ext := &external{client: fake}
	cr := &v1alpha1.Schedule{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.ScheduleSpec{ForProvider: v1alpha1.ScheduleParameters{
			Name: "Work", Icon: strPtr("mdi:briefcase"),
			// Intentionally unsorted and using "HH:MM" to exercise semantic
			// comparison and ordering.
			Monday: []v1alpha1.ScheduleTimeRange{
				{From: "13:00", To: "17:00", Data: map[string]apiextensionsv1.JSON{"level": rawJSON("2")}},
				{From: "08:00", To: "12:00", Data: map[string]apiextensionsv1.JSON{"mode": rawJSON(`"focus"`), "active": rawJSON("true")}},
			},
			Tuesday: []v1alpha1.ScheduleTimeRange{{From: "09:00", To: "24:00"}},
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "work" {
		t.Errorf("external-name = %q, want work", got)
	}
	if len(fake.created) != 1 || len(fake.created[0].Monday) != 2 || len(fake.created[0].Tuesday) != 1 {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "work" || cr.Status.AtProvider.Name != "Work" ||
		len(cr.Status.AtProvider.Monday) != 2 || cr.Status.AtProvider.Monday[0].From != "08:00:00" ||
		string(cr.Status.AtProvider.Monday[0].Data["mode"].Raw) != `"focus"` ||
		string(cr.Status.AtProvider.Monday[1].Data["level"].Raw) != "2" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	// Spec ranges unsorted/"HH:MM" match HA sorted/"HH:MM:SS" observations.
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: clear icon and Monday data, add Wednesday.
	cr.Spec.ForProvider.Icon = nil
	cr.Spec.ForProvider.Monday = []v1alpha1.ScheduleTimeRange{{From: "08:00", To: "12:00"}}
	cr.Spec.ForProvider.Wednesday = []v1alpha1.ScheduleTimeRange{{From: "18:00", To: "20:00"}}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Icon != nil || len(fake.updated[0].Monday) != 1 || len(fake.updated[0].Wednesday) != 1 {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Icon != nil || len(cr.Status.AtProvider.Monday) != 1 || len(cr.Status.AtProvider.Wednesday) != 1 {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"work"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestScheduleAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.ScheduleEntry{{
		ID: "existing", Name: "Existing", Icon: strPtr("mdi:calendar"),
		Monday: []ha.ScheduleTimeRange{{From: "08:00:00", To: "12:00:00", Data: map[string]any{"mode": "focus", "level": float64(2)}}},
	}}}
	ext := &external{client: fake}
	cr := &v1alpha1.Schedule{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec: v1alpha1.ScheduleSpec{ForProvider: v1alpha1.ScheduleParameters{
			Name: "Existing", Icon: strPtr("mdi:calendar"),
			Monday: []v1alpha1.ScheduleTimeRange{{From: "08:00", To: "12:00", Data: map[string]apiextensionsv1.JSON{
				"mode": rawJSON(`"focus"`), "level": rawJSON("2"),
			}}},
		}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "missing"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	badCases := []v1alpha1.ScheduleParameters{
		{Name: ""},
		{Name: "Bad", Monday: []v1alpha1.ScheduleTimeRange{{From: "8am", To: "12:00"}}},
		{Name: "Bad", Monday: []v1alpha1.ScheduleTimeRange{{From: "12:00", To: "08:00"}}},
		{Name: "Bad", Monday: []v1alpha1.ScheduleTimeRange{{From: "08:00", To: "12:00"}, {From: "11:00", To: "13:00"}}},
		{Name: "Bad", Monday: []v1alpha1.ScheduleTimeRange{{From: "24:00", To: "24:00"}}},
		{Name: "Bad", Tuesday: []v1alpha1.ScheduleTimeRange{{From: "08:00", To: "09:00", Data: map[string]apiextensionsv1.JSON{"nested": rawJSON(`{"a":1}`)}}}},
		{Name: "Bad", Tuesday: []v1alpha1.ScheduleTimeRange{{From: "08:00", To: "09:00", Data: map[string]apiextensionsv1.JSON{"nil": rawJSON(`null`)}}}},
	}
	for i, p := range badCases {
		if _, err := ext.Create(ctx, &v1alpha1.Schedule{Spec: v1alpha1.ScheduleSpec{ForProvider: p}}); err == nil {
			t.Errorf("Create(bad case %d) error = nil, want validation error", i)
		}
	}
	fake.createErr = errors.New("invalid_format: overlapping ranges")
	fresh := &v1alpha1.Schedule{Spec: v1alpha1.ScheduleSpec{ForProvider: v1alpha1.ScheduleParameters{Name: "Dup"}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "overlapping ranges") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	// Update validates before calling HA.
	badUpdate := &v1alpha1.Schedule{
		ObjectMeta: metav1.ObjectMeta{Name: "x", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec:       v1alpha1.ScheduleSpec{ForProvider: v1alpha1.ScheduleParameters{Name: "Bad", Monday: []v1alpha1.ScheduleTimeRange{{From: "10:00", To: "09:00"}}}},
	}
	if _, err := ext.Update(ctx, badUpdate); err == nil {
		t.Fatal("Update(invalid ranges) error = nil, want validation error")
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update schedule helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.Schedule{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
