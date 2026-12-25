package integrationoptions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
	"github.com/holybitsllc/provider-homeassistant/internal/steps"
)

type fakeOptionsClient struct {
	entry    ha.ConfigEntry
	exists   bool
	form     *ha.OptionsForm
	readErr  error
	runSteps []map[string]map[string]any
	runErr   error
	readCall int
	delCall  int
}

func (f *fakeOptionsClient) GetConfigEntry(_ context.Context, entryID string) (ha.ConfigEntry, bool, error) {
	if !f.exists {
		return ha.ConfigEntry{}, false, nil
	}
	e := f.entry
	e.EntryID = entryID
	return e, true, nil
}

func (f *fakeOptionsClient) ReadOptionsForm(_ context.Context, _ string) (*ha.OptionsForm, error) {
	f.readCall++
	if f.readErr != nil {
		return nil, f.readErr
	}
	form := *f.form
	return &form, nil
}

func (f *fakeOptionsClient) RunOptionsFlow(_ context.Context, _ string, s map[string]map[string]any) error {
	f.runSteps = append(f.runSteps, s)
	return f.runErr
}

func raw(s string) apiextensionsv1.JSON { return apiextensionsv1.JSON{Raw: []byte(s)} }

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := corev1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := v1alpha1.SchemeBuilder.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestIntegrationOptionsCreateMergesSensitiveStepsAndDeleteNoop(t *testing.T) {
	ctx := context.Background()
	const (
		secretToken = "secret-options-token-value"
		secretHost  = "secret-options-host"
	)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "opts", Namespace: "crossplane-system", ResourceVersion: "7"},
		Data:       map[string][]byte{"steps": []byte(`{"init":{"token":"` + secretToken + `","host":"` + secretHost + `"}}`)},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret).Build()
	fakeClient := &fakeOptionsClient{
		exists: true,
		entry:  ha.ConfigEntry{EntryID: "entry-1", Domain: "shelly", SupportsOptions: true},
		form: &ha.OptionsForm{
			FlowID: "of-1", StepID: "init",
			Fields:  []ha.FormField{{Name: "host"}, {Name: "api_key"}, {Name: "token"}},
			Current: map[string]any{},
		},
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.IntegrationOptions{
		ObjectMeta: metav1.ObjectMeta{Name: "shelly-opts", Namespace: "crossplane-system"},
		Spec: v1alpha1.IntegrationOptionsSpec{ForProvider: v1alpha1.IntegrationOptionsParameters{
			EntryID:                 "entry-1",
			Steps:                   map[string]apiextensionsv1.JSON{"init": raw(`{"host":"spec-host","api_key":"spec-key"}`)},
			SensitiveStepsSecretRef: &v1alpha1.SecretKeySelector{Name: "opts", Key: "steps"},
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}

	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := cr.Annotations["crossplane.io/external-name"]; got != "entry-1" {
		t.Errorf("external-name = %q, want entry-1", got)
	}
	if len(fakeClient.runSteps) != 1 {
		t.Fatalf("RunOptionsFlow calls = %d, want 1", len(fakeClient.runSteps))
	}
	init := fakeClient.runSteps[0]["init"]
	if init["host"] != secretHost || init["token"] != secretToken || init["api_key"] != "spec-key" {
		t.Errorf("merged options step = %v", init)
	}
	if cr.Status.AtProvider.EntryID != "entry-1" || cr.Status.AtProvider.StepsHash == "" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	statusJSON, _ := json.Marshal(cr.Status)
	for _, leaked := range []string{secretToken, secretHost} {
		if strings.Contains(string(statusJSON), leaked) {
			t.Errorf("status leaked %q: %s", leaked, statusJSON)
		}
	}

	// Delete is a no-op that leaves options in Home Assistant untouched.
	runCalls := len(fakeClient.runSteps)
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fakeClient.runSteps) != runCalls {
		t.Errorf("Delete called RunOptionsFlow; it must leave options unchanged")
	}
}

func TestIntegrationOptionsEntryRefMenuUnsupportedAndMissingEntry(t *testing.T) {
	ctx := context.Background()
	integration := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{
			Name: "shelly", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "entry-9"},
		},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(integration).Build()
	fakeClient := &fakeOptionsClient{
		exists:  true,
		entry:   ha.ConfigEntry{EntryID: "entry-9", Domain: "shelly", SupportsOptions: true},
		readErr: fmt.Errorf("%w: options flow for config entry entry-9 showed menu step \"init\"", ha.ErrOptionsMenuUnsupported),
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.IntegrationOptions{
		ObjectMeta: metav1.ObjectMeta{
			Name: "shelly-opts", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "entry-9"},
		},
		Spec: v1alpha1.IntegrationOptionsSpec{ForProvider: v1alpha1.IntegrationOptionsParameters{
			EntryRef: &v1alpha1.LocalReference{Name: "shelly"},
		}},
	}
	_, err := ext.Observe(ctx, cr)
	if !errors.Is(err, ha.ErrOptionsMenuUnsupported) {
		t.Fatalf("Observe() error = %v, want ErrOptionsMenuUnsupported", err)
	}

	// entryRef to an Integration that has not been created yet is a clear error.
	noExt := &v1alpha1.IntegrationOptions{
		ObjectMeta: metav1.ObjectMeta{
			Name: "other", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "entry-8"},
		},
		Spec: v1alpha1.IntegrationOptionsSpec{ForProvider: v1alpha1.IntegrationOptionsParameters{
			EntryRef: &v1alpha1.LocalReference{Name: "missing"},
		}},
	}
	if _, err := ext.Observe(ctx, noExt); err == nil || !strings.Contains(err.Error(), "cannot get referenced Integration") {
		t.Fatalf("Observe(missing ref) error = %v", err)
	}

	// Entry missing in HA: Observe reports not exists, Create errors clearly.
	missingClient := &fakeOptionsClient{exists: false}
	extMissing := &external{client: missingClient, kube: kube, namespace: "crossplane-system"}
	missingCR := &v1alpha1.IntegrationOptions{
		ObjectMeta: metav1.ObjectMeta{
			Name: "m", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "entry-none"},
		},
		Spec: v1alpha1.IntegrationOptionsSpec{ForProvider: v1alpha1.IntegrationOptionsParameters{EntryID: "entry-none"}},
	}
	obs, err := extMissing.Observe(ctx, missingCR)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(missing entry) = %+v, %v", obs, err)
	}
	if _, err := extMissing.Create(ctx, missingCR); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("Create(missing entry) error = %v, want not found", err)
	}
}

func TestIntegrationOptionsObserveDriftAndUpdate(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	fakeClient := &fakeOptionsClient{
		exists: true,
		entry:  ha.ConfigEntry{EntryID: "entry-1", Domain: "shelly", SupportsOptions: true},
		form: &ha.OptionsForm{
			FlowID: "of-1", StepID: "init",
			Fields:  []ha.FormField{{Name: "host"}, {Name: "port"}, {Name: "other"}},
			Current: map[string]any{"host": "old-host", "port": float64(8123), "other": "untouched"},
		},
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.IntegrationOptions{
		ObjectMeta: metav1.ObjectMeta{
			Name: "opts", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "entry-1"},
		},
		Spec: v1alpha1.IntegrationOptionsSpec{ForProvider: v1alpha1.IntegrationOptionsParameters{
			EntryID: "entry-1",
			Steps:   map[string]apiextensionsv1.JSON{"init": raw(`{"host":"new-host","port":8123}`)},
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want exists and drift", obs, err)
	}
	if cr.Status.AtProvider.StepID != "init" || cr.Status.AtProvider.EntryID != "entry-1" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fakeClient.runSteps) != 1 || fakeClient.runSteps[0]["init"]["host"] != "new-host" {
		t.Errorf("RunOptionsFlow calls = %v", fakeClient.runSteps)
	}
	digest := steps.Digest(cr.Spec.ForProvider.Steps, "")
	if cr.Status.AtProvider.StepsHash != digest {
		t.Errorf("StepsHash = %q, want %q", cr.Status.AtProvider.StepsHash, digest)
	}

	// Simulate HA applying the new value: now up to date despite "other" differing.
	fakeClient.form.Current["host"] = "new-host"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v; want up to date", obs, err)
	}

	// UI drift on a managed field is detected even though the digest matches.
	fakeClient.form.Current["host"] = "ui-host"
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(UI drift) = %+v, %v; want drift", obs, err)
	}

	// Spec change is detected via the digest.
	fakeClient.form.Current["host"] = "new-host"
	cr.Spec.ForProvider.Steps["init"] = raw(`{"host":"newer-host","port":8123}`)
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(spec change) = %+v, %v; want drift", obs, err)
	}
}

func TestIntegrationOptionsSensitiveSecretRotationAndNonFirstStep(t *testing.T) {
	ctx := context.Background()
	const oldKey = "old-secret-key"
	newSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "opts", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"steps": []byte(`{"advanced":{"api_key":"` + oldKey + `"}}`)},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(newSecret).Build()
	fakeClient := &fakeOptionsClient{
		exists: true,
		entry:  ha.ConfigEntry{EntryID: "entry-1", Domain: "shelly", SupportsOptions: true},
		form: &ha.OptionsForm{
			FlowID: "of-1", StepID: "init",
			Fields:  []ha.FormField{{Name: "host"}},
			Current: map[string]any{"host": "h"},
		},
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.IntegrationOptions{
		ObjectMeta: metav1.ObjectMeta{
			Name: "opts", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "entry-1"},
		},
		Spec: v1alpha1.IntegrationOptionsSpec{ForProvider: v1alpha1.IntegrationOptionsParameters{
			EntryID:                 "entry-1",
			Steps:                   map[string]apiextensionsv1.JSON{"advanced": raw(`{"x":"1"}`)},
			SensitiveStepsSecretRef: &v1alpha1.SecretKeySelector{Name: "opts", Key: "steps"},
		}},
	}

	// Steps target a later form, so the first observation applies once.
	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(first) = %+v, %v; want drift to apply non-first step", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if got := fakeClient.runSteps[0]["advanced"]["api_key"]; got != oldKey {
		t.Errorf("applied advanced api_key = %v, want %v", got, oldKey)
	}

	// After Update the digest matches and the unobservable step is stable.
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after update) = %+v, %v; want up to date", obs, err)
	}

	// Rotate the sensitive Secret: resourceVersion changes, digest changes,
	// and Update is triggered with the new secret value.
	const newKey = "rotated-secret-key"
	updated := &corev1.Secret{}
	if err := kube.Get(ctx, types.NamespacedName{Name: "opts", Namespace: "crossplane-system"}, updated); err != nil {
		t.Fatal(err)
	}
	oldRV := updated.ResourceVersion
	updated.Data["steps"] = []byte(`{"advanced":{"api_key":"` + newKey + `"}}`)
	if err := kube.Update(ctx, updated); err != nil {
		t.Fatalf("update secret: %v", err)
	}
	if updated.ResourceVersion == oldRV {
		t.Fatalf("fake client did not advance secret resourceVersion (%q)", oldRV)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(rotated secret) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(rotated) error: %v", err)
	}
	if got := fakeClient.runSteps[len(fakeClient.runSteps)-1]["advanced"]["api_key"]; got != newKey {
		t.Errorf("applied rotated api_key = %v, want %v", got, newKey)
	}
}

func TestIntegrationOptionsEmptyStepsAndIdentityMismatch(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	fakeClient := &fakeOptionsClient{
		exists: true,
		entry:  ha.ConfigEntry{EntryID: "entry-1", Domain: "shelly", SupportsOptions: true},
		form:   &ha.OptionsForm{FlowID: "of-1", StepID: "init", Current: map[string]any{"host": "h"}},
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.IntegrationOptions{
		ObjectMeta: metav1.ObjectMeta{
			Name: "opts", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "entry-1"},
		},
		Spec: v1alpha1.IntegrationOptionsSpec{ForProvider: v1alpha1.IntegrationOptionsParameters{EntryID: "entry-1"}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(empty steps) = %+v, %v; want exists and up to date", obs, err)
	}
	if fakeClient.readCall != 1 {
		t.Errorf("ReadOptionsForm calls = %d, want 1", fakeClient.readCall)
	}
	if cr.Status.AtProvider.StepID != "init" {
		t.Errorf("StepID = %q", cr.Status.AtProvider.StepID)
	}

	cr.Annotations["crossplane.io/external-name"] = "entry-other"
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "entryId is immutable") {
		t.Fatalf("Observe(mismatch) error = %v, want entryId immutable", err)
	}
}
