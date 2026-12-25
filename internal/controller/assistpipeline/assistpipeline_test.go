package assistpipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakePipelineClient struct {
	pipelines     []ha.AssistPipeline
	preferred     string
	listErr       error
	createFields  ha.AssistPipelineFields
	createResult  *ha.AssistPipeline
	createErr     error
	updateID      string
	updateFields  ha.AssistPipelineFields
	updateResult  *ha.AssistPipeline
	updateErr     error
	deleteID      string
	deleteErr     error
	updateCallCnt int
}

func (f *fakePipelineClient) ListAssistPipelines(_ context.Context) ([]ha.AssistPipeline, string, error) {
	return f.pipelines, f.preferred, f.listErr
}

func (f *fakePipelineClient) CreateAssistPipeline(_ context.Context, fields ha.AssistPipelineFields) (*ha.AssistPipeline, error) {
	f.createFields = fields
	if f.createErr != nil {
		return nil, f.createErr
	}
	return f.createResult, nil
}

func (f *fakePipelineClient) UpdateAssistPipeline(_ context.Context, id string, fields ha.AssistPipelineFields) (*ha.AssistPipeline, error) {
	f.updateCallCnt++
	f.updateID = id
	f.updateFields = fields
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	return f.updateResult, nil
}

func (f *fakePipelineClient) DeleteAssistPipeline(_ context.Context, id string) error {
	f.deleteID = id
	return f.deleteErr
}

func strPtr(s string) *string { return &s }

func pipelineSpec() v1alpha1.AssistPipelineParameters {
	return v1alpha1.AssistPipelineParameters{
		Name:                 "Kitchen",
		Language:             "en",
		ConversationEngine:   "conversation.home_assistant",
		ConversationLanguage: "en",
		STTEngine:            strPtr("stt.whisper"),
		STTLanguage:          strPtr("en"),
		TTSEngine:            strPtr("tts.piper"),
		TTSLanguage:          strPtr("en"),
		TTSVoice:             strPtr("en_US-amy"),
		WakeWordEntity:       strPtr("wake_word.ok_nabu"),
		WakeWordID:           strPtr("ok_nabu"),
		PreferLocalIntents:   boolPtr(true),
	}
}

func TestAssistPipelineLifecycle(t *testing.T) {
	ctx := context.Background()
	created := ha.AssistPipeline{
		ID: "01PIPE", Name: "Kitchen", Language: "en",
		ConversationEngine: "conversation.home_assistant", ConversationLanguage: "en",
		STTEngine: strPtr("stt.whisper"), STTLanguage: strPtr("en"),
		TTSEngine: strPtr("tts.piper"), TTSLanguage: strPtr("en"), TTSVoice: strPtr("en_US-amy"),
		WakeWordEntity: strPtr("wake_word.ok_nabu"), WakeWordID: strPtr("ok_nabu"),
		PreferLocalIntents: true,
	}
	fakeClient := &fakePipelineClient{
		pipelines:    []ha.AssistPipeline{created},
		preferred:    "01PIPE",
		createResult: &created,
	}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.AssistPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "kitchen"},
		Spec:       v1alpha1.AssistPipelineSpec{ForProvider: pipelineSpec()},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}

	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "01PIPE" {
		t.Errorf("external-name = %q, want 01PIPE", got)
	}
	if fakeClient.createFields.PreferLocalIntents != true || fakeClient.createFields.STTEngine == nil || *fakeClient.createFields.STTEngine != "stt.whisper" {
		t.Errorf("create fields = %+v", fakeClient.createFields)
	}
	if cr.Status.AtProvider.PipelineID != "01PIPE" || cr.Status.AtProvider.Name != "Kitchen" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.AtProvider.Preferred {
		t.Errorf("Preferred = false, want true from list preferred_pipeline")
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Drift in any managed field (here prefer_local_intents flipped off) triggers Update.
	fakeClient.pipelines[0].PreferLocalIntents = false
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}

	updated := created
	updated.Name = "Kitchen Renamed"
	fakeClient.updateResult = &updated
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if fakeClient.updateID != "01PIPE" || fakeClient.updateFields.Name != "Kitchen" || !fakeClient.updateFields.PreferLocalIntents {
		t.Errorf("update id=%q fields=%+v", fakeClient.updateID, fakeClient.updateFields)
	}
	if cr.Status.AtProvider.Name != "Kitchen Renamed" || !cr.Status.AtProvider.Preferred {
		t.Errorf("status after update = %+v", cr.Status.AtProvider)
	}

	// nil preferLocalIntents must be sent as false.
	cr.Spec.ForProvider.PreferLocalIntents = nil
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(nil preferLocal) error: %v", err)
	}
	if fakeClient.updateFields.PreferLocalIntents {
		t.Errorf("nil preferLocalIntents sent as true, want false")
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if fakeClient.deleteID != "01PIPE" {
		t.Errorf("delete id = %q", fakeClient.deleteID)
	}
}

func TestAssistPipelineAdoptionAndNotFound(t *testing.T) {
	ctx := context.Background()
	existing := ha.AssistPipeline{
		ID: "01ADOPT", Name: "Kitchen", Language: "en",
		ConversationEngine: "conversation.home_assistant", ConversationLanguage: "en",
		STTEngine: strPtr("stt.whisper"), STTLanguage: strPtr("en"),
		TTSEngine: strPtr("tts.piper"), TTSLanguage: strPtr("en"), TTSVoice: strPtr("en_US-amy"),
		WakeWordEntity: strPtr("wake_word.ok_nabu"), WakeWordID: strPtr("ok_nabu"),
		PreferLocalIntents: true,
	}
	fakeClient := &fakePipelineClient{pipelines: []ha.AssistPipeline{existing}, preferred: "other"}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.AssistPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "adopted", Annotations: map[string]string{"crossplane.io/external-name": "01ADOPT"}},
		Spec:       v1alpha1.AssistPipelineSpec{ForProvider: pipelineSpec()},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopted) = %+v, %v", obs, err)
	}
	if cr.Status.AtProvider.Preferred {
		t.Errorf("Preferred = true, want false because preferred_pipeline is other")
	}

	cr.Annotations["crossplane.io/external-name"] = "01GONE"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(gone) = %+v, %v; want not exists", obs, err)
	}
}

func TestAssistPipelineDeletePreferredError(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakePipelineClient{
		deleteErr: fmt.Errorf("%w: not_allowed", ha.ErrPreferredPipeline),
	}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.AssistPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "preferred", Annotations: map[string]string{"crossplane.io/external-name": "01PREF"}},
	}
	_, err := ext.Delete(ctx, cr)
	if err == nil {
		t.Fatal("Delete() error = nil, want preferred pipeline error")
	}
	if !errors.Is(err, ha.ErrPreferredPipeline) {
		t.Errorf("error = %v, want errors.Is ErrPreferredPipeline", err)
	}
	if !strings.Contains(err.Error(), "PreferredAssistPipeline") {
		t.Errorf("error = %v, want clear guidance", err)
	}
}

func boolPtr(b bool) *bool { return &b }
