package entityexposure

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
)

type exposeCall struct {
	assistants   []string
	entityIDs    []string
	shouldExpose bool
}

type fakeExposureClient struct {
	exposed   map[string]map[string]bool
	listErr   error
	calls     []exposeCall
	exposeErr error
}

func (f *fakeExposureClient) ListExposedEntities(_ context.Context) (map[string]map[string]bool, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.exposed, nil
}

func (f *fakeExposureClient) ExposeEntity(_ context.Context, assistants, entityIDs []string, shouldExpose bool) error {
	f.calls = append(f.calls, exposeCall{
		assistants:   append([]string(nil), assistants...),
		entityIDs:    append([]string(nil), entityIDs...),
		shouldExpose: shouldExpose,
	})
	return f.exposeErr
}

func TestEntityExposurePartialAssistants(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeExposureClient{exposed: map[string]map[string]bool{}}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.EntityExposure{
		ObjectMeta: metav1.ObjectMeta{Name: "kitchen-light"},
		Spec: v1alpha1.EntityExposureSpec{ForProvider: v1alpha1.EntityExposureParameters{
			EntityID:   "light.kitchen",
			Assistants: []string{"conversation", "cloud.alexa"},
			Expose:     true,
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "light.kitchen" {
		t.Errorf("external-name = %q, want light.kitchen", got)
	}
	if len(fakeClient.calls) != 1 {
		t.Fatalf("expose calls = %d, want 1", len(fakeClient.calls))
	}
	if !reflect.DeepEqual(fakeClient.calls[0].assistants, []string{"conversation", "cloud.alexa"}) || fakeClient.calls[0].shouldExpose != true || len(fakeClient.calls[0].entityIDs) != 1 || fakeClient.calls[0].entityIDs[0] != "light.kitchen" {
		t.Errorf("create expose call = %+v", fakeClient.calls[0])
	}

	// Partial state: only conversation is exposed; cloud.alexa absent means false.
	fakeClient.exposed = map[string]map[string]bool{
		"light.kitchen": {"conversation": true},
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(partial) = %+v, %v; want drift", obs, err)
	}
	if !reflect.DeepEqual(cr.Status.AtProvider.ExposedAssistants, []string{"conversation"}) {
		t.Errorf("ExposedAssistants = %v", cr.Status.AtProvider.ExposedAssistants)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	last := fakeClient.calls[len(fakeClient.calls)-1]
	if !reflect.DeepEqual(last.assistants, []string{"conversation", "cloud.alexa"}) || !last.shouldExpose {
		t.Errorf("update expose call = %+v", last)
	}

	// Both desired assistants exposed, plus an unrelated assistant: up to date.
	fakeClient.exposed = map[string]map[string]bool{
		"light.kitchen": {"conversation": true, "cloud.alexa": true, "cloud.google_assistant": true},
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(full) = %+v, %v; want up to date", obs, err)
	}
}

func TestEntityExposureFalseAndOtherAssistantsUntouched(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeExposureClient{
		exposed: map[string]map[string]bool{
			"light.kitchen": {"conversation": true, "cloud.google_assistant": true},
		},
	}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.EntityExposure{
		ObjectMeta: metav1.ObjectMeta{Name: "kitchen-light", Annotations: map[string]string{"crossplane.io/external-name": "light.kitchen"}},
		Spec: v1alpha1.EntityExposureSpec{ForProvider: v1alpha1.EntityExposureParameters{
			EntityID:   "light.kitchen",
			Assistants: []string{"conversation", "cloud.alexa"},
			Expose:     false,
		}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want drift because conversation=true", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	last := fakeClient.calls[len(fakeClient.calls)-1]
	if last.shouldExpose != false || !reflect.DeepEqual(last.assistants, []string{"conversation", "cloud.alexa"}) {
		t.Errorf("update expose call = %+v, want false for listed assistants only", last)
	}

	// Simulate HA clearing conversation; cloud.google_assistant remains exposed
	// but is outside the spec and must not cause drift or be touched.
	fakeClient.exposed = map[string]map[string]bool{
		"light.kitchen": {"cloud.google_assistant": true},
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(other assistant only) = %+v, %v; want up to date", obs, err)
	}

	// Observation also refreshes status; after Update merged status retains the
	// unrelated assistant, and Delete must not call expose because spec.expose
	// is false and no listed assistant is exposed.
	callsBefore := len(fakeClient.calls)
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fakeClient.calls) != callsBefore {
		t.Errorf("Delete touched assistants when nothing was exposed: %+v", fakeClient.calls[callsBefore:])
	}
}

func TestEntityExposureAdoptionAndDeleteCleanupBestEffort(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeExposureClient{
		exposed: map[string]map[string]bool{
			"light.kitchen": {"conversation": true, "cloud.alexa": true},
		},
	}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.EntityExposure{
		ObjectMeta: metav1.ObjectMeta{Name: "kitchen-light", Annotations: map[string]string{"crossplane.io/external-name": "light.kitchen"}},
		Spec: v1alpha1.EntityExposureSpec{ForProvider: v1alpha1.EntityExposureParameters{
			EntityID:   "light.kitchen",
			Assistants: []string{"conversation", "cloud.alexa"},
			Expose:     true,
		}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}

	// Cleanup is best effort: an HA error must not block deletion.
	fakeClient.exposeErr = errors.New("home assistant unavailable")
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error = %v, want nil (best effort)", err)
	}
	if len(fakeClient.calls) != 1 {
		t.Fatalf("delete expose calls = %d, want 1", len(fakeClient.calls))
	}
	cleanup := fakeClient.calls[0]
	if cleanup.shouldExpose != false || !reflect.DeepEqual(cleanup.assistants, []string{"conversation", "cloud.alexa"}) || cleanup.entityIDs[0] != "light.kitchen" {
		t.Errorf("cleanup call = %+v", cleanup)
	}
}

func TestEntityExposureIdentityMismatchAndUnsupportedAssistant(t *testing.T) {
	ext := &external{client: &fakeExposureClient{}}
	cr := &v1alpha1.EntityExposure{
		ObjectMeta: metav1.ObjectMeta{Name: "x", Annotations: map[string]string{"crossplane.io/external-name": "light.other"}},
		Spec: v1alpha1.EntityExposureSpec{ForProvider: v1alpha1.EntityExposureParameters{
			EntityID:   "light.kitchen",
			Assistants: []string{"conversation"},
			Expose:     true,
		}},
	}
	if _, err := ext.Observe(context.Background(), cr); err == nil || !strings.Contains(err.Error(), "entityId is immutable") {
		t.Fatalf("Observe(mismatch) error = %v, want entityId immutable", err)
	}

	bad := &v1alpha1.EntityExposure{
		ObjectMeta: metav1.ObjectMeta{Name: "y"},
		Spec: v1alpha1.EntityExposureSpec{ForProvider: v1alpha1.EntityExposureParameters{
			EntityID:   "light.kitchen",
			Assistants: []string{"not-an-assistant"},
			Expose:     true,
		}},
	}
	if _, err := ext.Observe(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "unsupported assistant") {
		t.Fatalf("Observe(unsupported assistant) error = %v", err)
	}
}
