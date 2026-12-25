package preferredassistpipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakePreferredClient struct {
	pipelines  []ha.AssistPipeline
	preferred  string
	listErr    error
	setCalls   []string
	setErr     error
	deleteCall int
}

func (f *fakePreferredClient) ListAssistPipelines(_ context.Context) ([]ha.AssistPipeline, string, error) {
	return f.pipelines, f.preferred, f.listErr
}

func (f *fakePreferredClient) SetPreferredAssistPipeline(_ context.Context, id string) error {
	f.setCalls = append(f.setCalls, id)
	if f.setErr != nil {
		return f.setErr
	}
	f.preferred = id
	return nil
}

func TestPreferredAssistPipelineLifecycle(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakePreferredClient{
		pipelines: []ha.AssistPipeline{{ID: "p1", Name: "Main"}, {ID: "p2", Name: "Backup"}},
		preferred: "p1",
	}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.PreferredAssistPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "preferred"},
		Spec:       v1alpha1.PreferredAssistPipelineSpec{ForProvider: v1alpha1.PreferredAssistPipelineParameters{PipelineID: "p2"}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}

	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != ExternalName {
		t.Errorf("external-name = %q, want %q", got, ExternalName)
	}
	if len(fakeClient.setCalls) != 1 || fakeClient.setCalls[0] != "p2" {
		t.Errorf("set preferred calls = %v", fakeClient.setCalls)
	}
	if cr.Status.AtProvider.PipelineID != "p2" || cr.Status.AtProvider.Name != "Backup" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}

	// External drift: HA preferred pipeline changed back to p1.
	fakeClient.preferred = "p1"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if cr.Status.AtProvider.PipelineID != "p1" || cr.Status.AtProvider.Name != "Main" {
		t.Errorf("status (observed preferred p1) = %+v", cr.Status.AtProvider)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fakeClient.setCalls) != 2 || fakeClient.setCalls[1] != "p2" {
		t.Errorf("set preferred calls = %v", fakeClient.setCalls)
	}

	// Spec change triggers Update that sets the new preferred pipeline.
	cr.Spec.ForProvider.PipelineID = "p1"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(spec change) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(spec change) error: %v", err)
	}

	// Delete only forgets: no HA mutation, no error.
	callsBefore := len(fakeClient.setCalls)
	preferredBefore := fakeClient.preferred
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fakeClient.setCalls) != callsBefore {
		t.Errorf("Delete mutated HA preference: calls=%v", fakeClient.setCalls)
	}
	if fakeClient.preferred != preferredBefore {
		t.Errorf("Delete changed preferred pipeline: %q -> %q", preferredBefore, fakeClient.preferred)
	}
}

func TestPreferredAssistPipelineInvalidExternalName(t *testing.T) {
	ext := &external{client: &fakePreferredClient{}}
	cr := &v1alpha1.PreferredAssistPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "x", Annotations: map[string]string{"crossplane.io/external-name": "other"}},
		Spec:       v1alpha1.PreferredAssistPipelineSpec{ForProvider: v1alpha1.PreferredAssistPipelineParameters{PipelineID: "p1"}},
	}
	if _, err := ext.Observe(context.Background(), cr); err == nil || !strings.Contains(err.Error(), "external-name") {
		t.Fatalf("Observe() error = %v, want invalid external-name", err)
	}
}

func TestPreferredAssistPipelineSetMissingPipelineError(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakePreferredClient{
		pipelines: []ha.AssistPipeline{{ID: "p1", Name: "Main"}},
		preferred: "p1",
		setErr:    errors.New("cannot set preferred Assist pipeline p-missing: home assistant error not_found: unknown item"),
	}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.PreferredAssistPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "preferred"},
		Spec:       v1alpha1.PreferredAssistPipelineSpec{ForProvider: v1alpha1.PreferredAssistPipelineParameters{PipelineID: "p-missing"}},
	}
	if _, err := ext.Create(ctx, cr); err == nil || !strings.Contains(err.Error(), "p-missing") {
		t.Fatalf("Create() error = %v, want missing pipeline error", err)
	}
	if _, err := ext.Create(ctx, &v1alpha1.PreferredAssistPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "x"},
		Spec:       v1alpha1.PreferredAssistPipelineSpec{ForProvider: v1alpha1.PreferredAssistPipelineParameters{PipelineID: "p-missing"}},
	}); !errors.Is(err, fakeClient.setErr) {
		t.Fatalf("Create() error = %v, want wrapped set error", err)
	}
}
