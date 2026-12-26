package exposenewentities

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
)

type fakeExposeClient struct {
	values   map[string]bool
	getErr   error
	setErr   error
	setCalls []string
}

func (f *fakeExposeClient) GetExposeNewEntities(_ context.Context, assistant string) (bool, error) {
	if f.getErr != nil {
		return false, f.getErr
	}
	return f.values[assistant], nil
}

func (f *fakeExposeClient) SetExposeNewEntities(_ context.Context, assistant string, exposeNew bool) error {
	if f.setErr != nil {
		return f.setErr
	}
	if f.values == nil {
		f.values = map[string]bool{}
	}
	f.values[assistant] = exposeNew
	f.setCalls = append(f.setCalls, assistant)
	return nil
}

func TestExposeNewEntitiesLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakeExposeClient{values: map[string]bool{"conversation": true}}
	ext := &external{client: fake}
	cr := &v1alpha1.ExposeNewEntities{
		ObjectMeta: metav1.ObjectMeta{Name: "conversation-expose", Namespace: "crossplane-system"},
		Spec:       v1alpha1.ExposeNewEntitiesSpec{ForProvider: v1alpha1.ExposeNewEntitiesParameters{Assistant: "conversation", ExposeNew: false}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "conversation" {
		t.Errorf("external-name = %q, want conversation", meta.GetExternalName(cr))
	}
	if fake.values["conversation"] {
		t.Errorf("setting not applied on create")
	}
	if cr.Status.AtProvider.Assistant != "conversation" || cr.Status.AtProvider.ExposeNew {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}

	// External drift is detected.
	fake.values["conversation"] = true
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if cr.Status.AtProvider.ExposeNew != true {
		t.Errorf("observed status exposeNew = %v, want true", cr.Status.AtProvider.ExposeNew)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if fake.values["conversation"] {
		t.Errorf("Update did not set exposeNew=false")
	}
	if cr.Status.AtProvider.ExposeNew {
		t.Errorf("status after update exposeNew = true, want false")
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	// Delete is a no-op that leaves the setting untouched.
	fake.values["conversation"] = true
	callsBefore := len(fake.setCalls)
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fake.setCalls) != callsBefore || !fake.values["conversation"] {
		t.Errorf("Delete modified the setting")
	}
}

func TestExposeNewEntitiesAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeExposeClient{values: map[string]bool{"cloud.google_assistant": true}}
	ext := &external{client: fake}
	adopt := &v1alpha1.ExposeNewEntities{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopt", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "cloud.google_assistant"},
		},
		Spec: v1alpha1.ExposeNewEntitiesSpec{ForProvider: v1alpha1.ExposeNewEntitiesParameters{Assistant: "cloud.google_assistant", ExposeNew: true}},
	}
	obs, err := ext.Observe(ctx, adopt)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	adopt.Annotations["crossplane.io/external-name"] = "cloud.alexa"
	if _, err := ext.Observe(ctx, adopt); err == nil || !strings.Contains(err.Error(), "must equal") {
		t.Fatalf("Observe(mismatch) error = %v, want immutable error", err)
	}

	bad := &v1alpha1.ExposeNewEntities{
		ObjectMeta: metav1.ObjectMeta{Name: "bad", Namespace: "crossplane-system"},
		Spec:       v1alpha1.ExposeNewEntitiesSpec{ForProvider: v1alpha1.ExposeNewEntitiesParameters{Assistant: "unknown", ExposeNew: true}},
	}
	if _, err := ext.Observe(ctx, bad); err == nil || !strings.Contains(err.Error(), "unsupported assistant") {
		t.Fatalf("Observe(bad assistant) error = %v", err)
	}
	if _, err := ext.Create(ctx, bad); err == nil || !strings.Contains(err.Error(), "unsupported assistant") {
		t.Fatalf("Create(bad assistant) error = %v", err)
	}

	fake.setErr = errors.New("boom")
	fresh := &v1alpha1.ExposeNewEntities{
		ObjectMeta: metav1.ObjectMeta{Name: "fresh", Namespace: "crossplane-system"},
		Spec:       v1alpha1.ExposeNewEntitiesSpec{ForProvider: v1alpha1.ExposeNewEntitiesParameters{Assistant: "cloud.alexa", ExposeNew: true}},
	}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "cannot set") {
		t.Fatalf("Create(error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create")
	}

	adopt.Annotations["crossplane.io/external-name"] = "cloud.google_assistant"
	fake.setErr = nil
	fake.getErr = errors.New("get boom")
	if _, err := ext.Observe(ctx, adopt); err == nil || !strings.Contains(err.Error(), "cannot observe") {
		t.Fatalf("Observe(get error) = %v", err)
	}
}
