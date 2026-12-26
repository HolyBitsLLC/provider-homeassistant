package label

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

type fakeLabelClient struct {
	labels    []ha.LabelEntry
	nextID    string
	createErr error
	updateErr error
	deleteErr error
	created   []ha.LabelFields
	updated   []ha.LabelFields
	deleted   []string
}

func cloneLabel(l ha.LabelEntry) ha.LabelEntry {
	cp := l
	if l.Color != nil {
		v := *l.Color
		cp.Color = &v
	}
	if l.Description != nil {
		v := *l.Description
		cp.Description = &v
	}
	if l.Icon != nil {
		v := *l.Icon
		cp.Icon = &v
	}
	return cp
}

func (f *fakeLabelClient) ListLabels(_ context.Context) ([]ha.LabelEntry, error) {
	out := make([]ha.LabelEntry, len(f.labels))
	for i := range f.labels {
		out[i] = cloneLabel(f.labels[i])
	}
	return out, nil
}

func (f *fakeLabelClient) CreateLabel(_ context.Context, fields ha.LabelFields) (*ha.LabelEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	entry := ha.LabelEntry{LabelID: f.nextID, Name: fields.Name, Color: fields.Color, Description: fields.Description, Icon: fields.Icon}
	f.labels = append(f.labels, cloneLabel(entry))
	cp := cloneLabel(entry)
	return &cp, nil
}

func (f *fakeLabelClient) UpdateLabel(_ context.Context, labelID string, fields ha.LabelFields) (*ha.LabelEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	for i := range f.labels {
		if f.labels[i].LabelID != labelID {
			continue
		}
		f.labels[i].Name = fields.Name
		f.labels[i].Color = fields.Color
		f.labels[i].Description = fields.Description
		f.labels[i].Icon = fields.Icon
		cp := cloneLabel(f.labels[i])
		return &cp, nil
	}
	return nil, errors.New("not found")
}

func (f *fakeLabelClient) DeleteLabel(_ context.Context, labelID string) error {
	f.deleted = append(f.deleted, labelID)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	for i := range f.labels {
		if f.labels[i].LabelID == labelID {
			f.labels = append(f.labels[:i], f.labels[i+1:]...)
			break
		}
	}
	return nil
}

func strPtr(s string) *string { return &s }

func TestLabelLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeLabelClient{nextID: "important"}
	ext := &external{client: fake}
	cr := &v1alpha1.Label{
		ObjectMeta: metav1.ObjectMeta{Name: "important", Namespace: "crossplane-system"},
		Spec: v1alpha1.LabelSpec{ForProvider: v1alpha1.LabelParameters{
			Name: "Important", Color: strPtr("#ff0000"), Description: strPtr("Priority items"), Icon: strPtr("mdi:star"),
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "important" {
		t.Errorf("external-name = %q, want important", meta.GetExternalName(cr))
	}
	if cr.Status.AtProvider.LabelID != "important" || cr.Status.AtProvider.Name != "Important" || cr.Status.AtProvider.Color == nil || *cr.Status.AtProvider.Color != "#ff0000" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift: change name, clear color/description.
	cr.Spec.ForProvider.Name = "Critical"
	cr.Spec.ForProvider.Color = nil
	cr.Spec.ForProvider.Description = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Name != "Critical" || fake.updated[0].Color != nil || fake.updated[0].Description != nil || fake.updated[0].Icon == nil {
		t.Errorf("update fields = %+v", fake.updated)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if !reflect.DeepEqual(fake.deleted, []string{"important"}) {
		t.Errorf("deleted = %v", fake.deleted)
	}
}

func TestLabelAdoptionNotFoundAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeLabelClient{labels: []ha.LabelEntry{{
		LabelID: "l1", Name: "Important", Color: strPtr("red"), Description: strPtr("desc"), Icon: strPtr("mdi:tag"),
	}}}
	ext := &external{client: fake}
	cr := &v1alpha1.Label{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopt", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "l1"},
		},
		Spec: v1alpha1.LabelSpec{ForProvider: v1alpha1.LabelParameters{
			Name: "Important", Color: strPtr("red"), Description: strPtr("desc"), Icon: strPtr("mdi:tag"),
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

	fake.createErr = errors.New("invalid_info: The name Important (important) is already in use")
	fresh := &v1alpha1.Label{
		ObjectMeta: metav1.ObjectMeta{Name: "dup", Namespace: "crossplane-system"},
		Spec:       v1alpha1.LabelSpec{ForProvider: v1alpha1.LabelParameters{Name: "Important"}},
	}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("Create(duplicate) error = %v, want HA duplicate error", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	fake.updateErr = errors.New("boom")
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot update label") {
		t.Fatalf("Update(error) = %v", err)
	}
	noName := &v1alpha1.Label{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
