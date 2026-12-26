package inputtext

import (
	"context"
	"encoding/json"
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
	entries   []ha.InputTextEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.InputTextFields
	updated   []ha.InputTextFields
	deleted   []string
}

func (f *fakeClient) ListInputTexts(_ context.Context) ([]ha.InputTextEntry, error) {
	return f.entries, nil
}

func (f *fakeClient) CreateInputText(_ context.Context, fields ha.InputTextFields) (*ha.InputTextEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	e := ha.InputTextEntry{
		ID: f.nextID, Name: fields.Name, Min: intValue(fields.Min, 0), Max: int64Value(fields.Max, 100),
		Initial: strValue(fields.Initial, ""), Icon: fields.Icon, UnitOfMeasurement: fields.UnitOfMeasurement,
		Pattern: fields.Pattern, Mode: strValue(fields.Mode, "text"),
	}
	f.entries = append(f.entries, e)
	return &e, nil
}

func (f *fakeClient) UpdateInputText(_ context.Context, id string, fields ha.InputTextFields) (*ha.InputTextEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.entries {
		if f.entries[i].ID != id {
			continue
		}
		f.entries[i] = ha.InputTextEntry{
			ID: id, Name: fields.Name, Min: intValue(fields.Min, 0), Max: int64Value(fields.Max, 100),
			Initial: strValue(fields.Initial, ""), Icon: fields.Icon, UnitOfMeasurement: fields.UnitOfMeasurement,
			Pattern: fields.Pattern, Mode: strValue(fields.Mode, "text"),
		}
		cp := f.entries[i]
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeClient) DeleteInputText(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }
func strPtr(v string) *string { return &v }

func assertNoSecretInStatus(t *testing.T, cr *v1alpha1.InputText, secret string) {
	t.Helper()
	b, err := json.Marshal(cr.Status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	if strings.Contains(string(b), secret) {
		t.Fatalf("status leaked input_text initial: %s", string(b))
	}
	if strings.Contains(cr.Status.AtProvider.Name, secret) {
		t.Fatalf("status name leaked input_text initial")
	}
}

func TestInputTextLifecycleHidesInitial(t *testing.T) {
	ctx := context.Background()
	secret := "s3cr3t-initial-value"
	fake := &fakeClient{nextID: "pin"}
	ext := &external{client: fake}
	cr := &v1alpha1.InputText{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource"},
		Spec: v1alpha1.InputTextSpec{ForProvider: v1alpha1.InputTextParameters{
			Name: "PIN", Min: intPtr(4), Max: int64Ptr(32), Initial: strPtr(secret),
			Icon: strPtr("mdi:form-textbox"), UnitOfMeasurement: strPtr("chars"), Pattern: strPtr("[a-z0-9-]+"), Mode: strPtr("password"),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "pin" {
		t.Errorf("external-name = %q, want pin", got)
	}
	if len(fake.created) != 1 || fake.created[0].Initial == nil || *fake.created[0].Initial != secret {
		t.Errorf("create calls = %+v", fake.created)
	}
	if cr.Status.AtProvider.ID != "pin" || cr.Status.AtProvider.Min != 4 || cr.Status.AtProvider.Max != 32 ||
		cr.Status.AtProvider.Mode != "password" || cr.Status.AtProvider.Pattern == nil {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	assertNoSecretInStatus(t, cr, secret)

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}
	assertNoSecretInStatus(t, cr, secret)

	// Rotating the initial value (secret) is detected as drift and updated,
	// but still never appears in status.
	rotated := "n3w-s3cr3t-value"
	cr.Spec.ForProvider.Initial = strPtr(rotated)
	cr.Spec.ForProvider.Icon = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Initial == nil || *fake.updated[0].Initial != rotated || fake.updated[0].Icon != nil {
		t.Errorf("update calls = %+v", fake.updated)
	}
	assertNoSecretInStatus(t, cr, rotated)
	assertNoSecretInStatus(t, cr, secret)
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"pin"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestInputTextAdoptionDefaultsAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeClient{entries: []ha.InputTextEntry{{
		ID: "existing", Name: "Existing", Min: 0, Max: 100, Initial: "", Mode: "text",
	}}}
	ext := &external{client: fake}
	cr := &v1alpha1.InputText{
		ObjectMeta: metav1.ObjectMeta{Name: "anything", Annotations: map[string]string{"crossplane.io/external-name": "existing"}},
		Spec:       v1alpha1.InputTextSpec{ForProvider: v1alpha1.InputTextParameters{Name: "Existing"}},
	}
	// nil min/max/mode/initial match HA defaults 0/100/text/"".
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	cr.Annotations["crossplane.io/external-name"] = "missing"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}

	secret := "top-secret-short"
	invalid := &v1alpha1.InputText{Spec: v1alpha1.InputTextSpec{ForProvider: v1alpha1.InputTextParameters{
		Name: "Bad", Min: intPtr(4), Max: int64Ptr(8), Initial: strPtr("abc"), Mode: strPtr("password"),
	}}}
	if _, err := ext.Create(ctx, invalid); err == nil {
		t.Fatal("Create(short initial) error = nil, want validation error")
	} else if strings.Contains(err.Error(), "abc") {
		t.Fatalf("Create validation error leaked initial: %v", err)
	}
	invalid2 := &v1alpha1.InputText{Spec: v1alpha1.InputTextSpec{ForProvider: v1alpha1.InputTextParameters{
		Name: "Bad", Min: intPtr(4), Max: int64Ptr(8), Initial: strPtr(secret),
	}}}
	if _, err := ext.Create(ctx, invalid2); err == nil {
		t.Fatal("Create(short secret) error = nil, want validation error")
	} else if strings.Contains(err.Error(), secret) {
		t.Fatalf("Create validation error leaked initial: %v", err)
	}
	badCases := []v1alpha1.InputTextParameters{
		{Name: ""},
		{Name: "Bad", Min: intPtr(-1)},
		{Name: "Bad", Max: int64Ptr(0)},
		{Name: "Bad", Min: intPtr(10), Max: int64Ptr(5)},
		{Name: "Bad", Mode: strPtr("number")},
	}
	for i, p := range badCases {
		if _, err := ext.Create(ctx, &v1alpha1.InputText{Spec: v1alpha1.InputTextSpec{ForProvider: p}}); err == nil {
			t.Errorf("Create(bad case %d) error = nil, want validation error", i)
		}
	}
	fake.createErr = errors.New("invalid_format: bad pattern")
	fresh := &v1alpha1.InputText{Spec: v1alpha1.InputTextSpec{ForProvider: v1alpha1.InputTextParameters{Name: "Dup"}}}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "bad pattern") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update input_text helper") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.InputText{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
