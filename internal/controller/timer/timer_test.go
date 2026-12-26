package timer

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeClient struct {
	entries   []ha.TimerEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.TimerFields
	updated   []ha.TimerFields
	deleted   []string
}

func (f *fakeClient) ListTimers(_ context.Context) ([]ha.TimerEntry, error) {
	return f.entries, nil
}

func normalizeDuration(s string) string {
	secs, ok := parseTimePeriodSeconds(s)
	if !ok {
		return s
	}
	total := int64(secs)
	return func() string {
		h := total / 3600
		m := (total % 3600) / 60
		sec := total % 60
		return itoa(h) + ":" + two(m) + ":" + two(sec)
	}()
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var b []byte
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	return string(b)
}

func two(v int64) string {
	if v < 10 {
		return "0" + itoa(v)
	}
	return itoa(v)
}

func (f *fakeClient) CreateTimer(_ context.Context, fields ha.TimerFields) (*ha.TimerEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.TimerEntry{
		ID: f.nextID, Name: fields.Name, Icon: fields.Icon,
		Duration: normalizeDuration(strValue(fields.Duration, "0:00:00")), Restore: boolValue(fields.Restore, false),
	}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateTimer(_ context.Context, id string, fields ha.TimerFields) (*ha.TimerEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i] = ha.TimerEntry{
			ID: id, Name: fields.Name, Icon: fields.Icon,
			Duration: normalizeDuration(strValue(fields.Duration, "0:00:00")), Restore: boolValue(fields.Restore, false),
		}
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteTimer(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }

func TestTimerLifecycleNormalizesDuration(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{nextID: "tea"}
	ext := &external{client: fake}
	cr := &v1alpha1.Timer{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.TimerSpec{ForProvider: v1alpha1.TimerParameters{
			Name: "Tea Timer", Icon: strPtr("mdi:timer-outline"), Duration: strPtr("00:05:00"), Restore: boolPtr(true),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "tea" {
		t.Errorf("external-name = %q, want tea", got)
	}
	if len(fake.created) != 1 || fake.created[0].Duration == nil || *fake.created[0].Duration != "00:05:00" {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "tea" || cr.Status.AtProvider.Duration != "0:05:00" || !cr.Status.AtProvider.Restore {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	// "00:05:00" in spec matches HA's normalized "0:05:00" without drift.
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: change duration and clear icon/restore (default false).
	cr.Spec.ForProvider.Duration = strPtr("00:10:00")
	cr.Spec.ForProvider.Icon = nil
	cr.Spec.ForProvider.Restore = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Duration == nil || *fake.updated[0].Duration != "00:10:00" ||
		fake.updated[0].Icon != nil || fake.updated[0].Restore != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	if cr.Status.AtProvider.Duration != "0:10:00" || cr.Status.AtProvider.Restore || cr.Status.AtProvider.Icon != nil {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"tea"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestTimerAdoptionDefaultsAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.TimerEntry{{ID: "existing", Name: "Existing", Duration: "0:00:00", Restore: false}}}
	ext := &external{client: fake}
	cr := &v1alpha1.Timer{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec:       v1alpha1.TimerSpec{ForProvider: v1alpha1.TimerParameters{Name: "Existing"}},
	}
	// nil duration/restore match HA defaults "0:00:00"/false.
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "missing"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	for i, d := range []string{"", "5 minutes", "-00:01:00", "1:2:3:4"} {
		bad := &v1alpha1.Timer{Spec: v1alpha1.TimerSpec{ForProvider: v1alpha1.TimerParameters{Name: "Bad", Duration: strPtr(d)}}}
		if _, err := ext.Create(ctx, bad); err == nil {
			t.Errorf("Create(bad duration case %d) error = nil, want validation error", i)
		}
	}
	if _, err := ext.Create(ctx, &v1alpha1.Timer{Spec: v1alpha1.TimerSpec{ForProvider: v1alpha1.TimerParameters{Name: ""}}}); err == nil {
		t.Fatal("Create(empty name) error = nil, want validation error")
	}
	fake.createErr = errors.New("invalid_format: bad duration")
	fresh := &v1alpha1.Timer{Spec: v1alpha1.TimerSpec{ForProvider: v1alpha1.TimerParameters{Name: "Dup", Duration: strPtr("00:01:00")}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "bad duration") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update timer helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.Timer{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
