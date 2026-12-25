package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	xpv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
	"github.com/holybitsllc/provider-homeassistant/internal/steps"
)

type fakeIntegrationClient struct {
	entries       []ha.ConfigEntry
	getEntry      *ha.ConfigEntry
	listErr       error
	flowSteps     map[string]map[string]any
	flowEntryID   string
	flowErr       error
	deleted       []string
	deleteErr     error
	disabledCalls []bool
	titleCalls    []string
}

func (f *fakeIntegrationClient) ListConfigEntries(_ context.Context, domain string) ([]ha.ConfigEntry, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	if domain == "" {
		return f.entries, nil
	}
	var out []ha.ConfigEntry
	for _, e := range f.entries {
		if e.Domain == domain {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeIntegrationClient) GetConfigEntry(_ context.Context, entryID string) (ha.ConfigEntry, bool, error) {
	if f.getEntry != nil && f.getEntry.EntryID == entryID {
		return *f.getEntry, true, nil
	}
	for _, e := range f.entries {
		if e.EntryID == entryID {
			return e, true, nil
		}
	}
	return ha.ConfigEntry{}, false, nil
}

func (f *fakeIntegrationClient) RunConfigFlow(_ context.Context, _ string, s map[string]map[string]any) (string, error) {
	f.flowSteps = s
	if f.flowErr != nil {
		return "", f.flowErr
	}
	return f.flowEntryID, nil
}

func (f *fakeIntegrationClient) DeleteConfigEntry(_ context.Context, entryID string) error {
	f.deleted = append(f.deleted, entryID)
	return f.deleteErr
}

func (f *fakeIntegrationClient) SetConfigEntryDisabled(_ context.Context, _ string, disabled bool) error {
	f.disabledCalls = append(f.disabledCalls, disabled)
	return nil
}

func (f *fakeIntegrationClient) UpdateConfigEntryTitle(_ context.Context, _, title string) error {
	f.titleCalls = append(f.titleCalls, title)
	return nil
}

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

func raw(s string) apiextensionsv1.JSON { return apiextensionsv1.JSON{Raw: []byte(s)} }

func TestIntegrationCreateMergesSensitiveStepsWithoutLeaking(t *testing.T) {
	ctx := context.Background()
	const (
		secretPassword = "ultra-secret-password-value"
		secretToken    = "tok-secret-value"
	)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "shelly-steps", Namespace: "crossplane-system"},
		Data:       map[string][]byte{"steps": []byte(`{"user":{"password":"` + secretPassword + `","host":"secret-host"},"extra":{"token":"` + secretToken + `"}}`)},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret).Build()

	cr := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{Name: "shelly", Namespace: "crossplane-system"},
		Spec: v1alpha1.IntegrationSpec{ForProvider: v1alpha1.IntegrationParameters{
			Domain:                  "shelly",
			Steps:                   map[string]apiextensionsv1.JSON{"user": raw(`{"host":"spec-host","name":"Kitchen"}`)},
			SensitiveStepsSecretRef: &v1alpha1.SecretKeySelector{Name: "shelly-steps", Key: "steps"},
		}},
	}
	fakeClient := &fakeIntegrationClient{
		flowEntryID: "entry-abc",
		entries: []ha.ConfigEntry{{
			EntryID: "entry-abc", Domain: "shelly", Title: "Kitchen", State: "loaded", Source: "user",
		}},
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}

	obs, err := ext.Observe(ctx, cr)
	if err != nil {
		t.Fatalf("Observe(fresh) error: %v", err)
	}
	if obs.ResourceExists {
		t.Fatalf("Observe(fresh) ResourceExists = true, want false")
	}

	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "entry-abc" {
		t.Errorf("external-name = %q, want entry-abc", got)
	}
	user := fakeClient.flowSteps["user"]
	if user["host"] != "secret-host" || user["name"] != "Kitchen" || user["password"] != secretPassword {
		t.Errorf("merged user step = %v", user)
	}
	if fakeClient.flowSteps["extra"]["token"] != secretToken {
		t.Errorf("merged extra step = %v", fakeClient.flowSteps["extra"])
	}
	if cr.Status.AtProvider.EntryID != "entry-abc" || cr.Status.AtProvider.Title != "Kitchen" {
		t.Errorf("status atProvider = %+v", cr.Status.AtProvider)
	}
	if cr.Status.AtProvider.StepsHash != steps.Hash(cr.Spec.ForProvider.Steps) {
		t.Errorf("StepsHash = %q, want hash of spec steps", cr.Status.AtProvider.StepsHash)
	}
	statusJSON, _ := json.Marshal(cr.Status)
	for _, leaked := range []string{secretPassword, secretToken, "password", "token"} {
		if strings.Contains(string(statusJSON), leaked) {
			t.Errorf("status leaked %q: %s", leaked, statusJSON)
		}
	}
}

func TestIntegrationCreateMissingSensitiveSecretFailsCleanly(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	cr := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{Name: "shelly", Namespace: "crossplane-system"},
		Spec: v1alpha1.IntegrationSpec{ForProvider: v1alpha1.IntegrationParameters{
			Domain:                  "shelly",
			SensitiveStepsSecretRef: &v1alpha1.SecretKeySelector{Name: "missing", Key: "steps"},
		}},
	}
	fakeClient := &fakeIntegrationClient{flowEntryID: "should-not-be-used"}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	if _, err := ext.Create(ctx, cr); err == nil || !strings.Contains(err.Error(), "sensitiveStepsSecretRef") {
		t.Fatalf("Create() error = %v, want sensitiveStepsSecretRef error", err)
	}
	if fakeClient.flowSteps != nil {
		t.Errorf("config flow ran despite missing sensitive secret")
	}
}

func TestIntegrationObserveAdoptionAndUpdates(t *testing.T) {
	ctx := context.Background()
	disabledBy := "user"
	enabled := &ha.ConfigEntry{EntryID: "entry-1", Domain: "esphome", Title: "ESPHome", State: "loaded", Source: "user", DisabledBy: nil}
	fakeClient := &fakeIntegrationClient{entries: []ha.ConfigEntry{*enabled}}
	ext := &external{client: fakeClient}

	cr := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{Name: "esp", Annotations: map[string]string{"crossplane.io/external-name": "entry-1"}},
		Spec:       v1alpha1.IntegrationSpec{ForProvider: v1alpha1.IntegrationParameters{Domain: "esphome"}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil {
		t.Fatalf("Observe(adopt) error: %v", err)
	}
	if !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, want exists and up to date", obs)
	}
	if cr.Status.AtProvider.EntryID != "entry-1" || cr.Status.AtProvider.Title != "ESPHome" || cr.Status.AtProvider.StepsHash == "" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition = %+v, want Available", cr.Status.GetCondition(xpv1.TypeReady))
	}

	// Title drift triggers Update.
	title := "My ESPHome"
	cr.Spec.ForProvider.TitleOverride = &title
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(title drift) = %+v, %v", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(title) error: %v", err)
	}
	if len(fakeClient.titleCalls) != 1 || fakeClient.titleCalls[0] != title {
		t.Errorf("title calls = %v", fakeClient.titleCalls)
	}

	// Disabled drift triggers Update with disabled=true.
	cr.Spec.ForProvider.TitleOverride = nil
	cr.Spec.ForProvider.Disabled = boolPtr(true)
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(disabled drift) = %+v, %v", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(disabled=true) error: %v", err)
	}
	if len(fakeClient.disabledCalls) != 1 || fakeClient.disabledCalls[0] != true {
		t.Errorf("disabled calls = %v, want [true]", fakeClient.disabledCalls)
	}

	// Once HA reflects disabled_by=user, enabling triggers Update with false.
	fakeClient.entries[0].DisabledBy = &disabledBy
	cr.Spec.ForProvider.Disabled = boolPtr(false)
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(enable drift) = %+v, %v", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(disabled=false) error: %v", err)
	}
	if len(fakeClient.disabledCalls) != 2 || fakeClient.disabledCalls[1] != false {
		t.Errorf("disabled calls = %v, want [true false]", fakeClient.disabledCalls)
	}

	// Now reflecting enabled -> up to date.
	fakeClient.entries[0].DisabledBy = nil
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v", obs, err)
	}
}

func TestIntegrationStepsChangeRequiresRecreate(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeIntegrationClient{entries: []ha.ConfigEntry{{EntryID: "entry-1", Domain: "demo", Title: "Demo"}}}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Annotations: map[string]string{"crossplane.io/external-name": "entry-1"}},
		Spec: v1alpha1.IntegrationSpec{ForProvider: v1alpha1.IntegrationParameters{
			Domain: "demo",
			Steps:  map[string]apiextensionsv1.JSON{"user": raw(`{"host":"a"}`)},
		}},
	}
	if _, err := ext.Observe(ctx, cr); err != nil {
		t.Fatalf("Observe(initial) error: %v", err)
	}
	cr.Spec.ForProvider.Steps["user"] = raw(`{"host":"new-secret-host"}`)
	_, err := ext.Observe(ctx, cr)
	if err == nil {
		t.Fatal("Observe(changed steps) error = nil, want replacement error")
	}
	if !strings.Contains(err.Error(), "delete and recreate") {
		t.Errorf("error = %v, want delete and recreate guidance", err)
	}
	if strings.Contains(err.Error(), "new-secret-host") {
		t.Errorf("error leaked step value: %v", err)
	}
}

func TestIntegrationDomainMismatchDoesNotCreateDuplicate(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeIntegrationClient{
		entries:  nil,
		getEntry: &ha.ConfigEntry{EntryID: "entry-1", Domain: "esphome", Title: "ESP"},
	}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{Name: "shelly", Annotations: map[string]string{"crossplane.io/external-name": "entry-1"}},
		Spec:       v1alpha1.IntegrationSpec{ForProvider: v1alpha1.IntegrationParameters{Domain: "shelly"}},
	}
	_, err := ext.Observe(ctx, cr)
	if err == nil || !strings.Contains(err.Error(), "domain is immutable") {
		t.Fatalf("Observe() error = %v, want domain immutable", err)
	}
}

func TestIntegrationDelete(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeIntegrationClient{}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{Name: "x", Annotations: map[string]string{"crossplane.io/external-name": "entry-1"}},
	}
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fakeClient.deleted) != 1 || fakeClient.deleted[0] != "entry-1" {
		t.Errorf("deleted = %v", fakeClient.deleted)
	}
	noName := &v1alpha1.Integration{ObjectMeta: metav1.ObjectMeta{Name: "y"}}
	if _, err := ext.Delete(ctx, noName); err != nil || len(fakeClient.deleted) != 1 {
		t.Errorf("Delete(no external-name) error=%v deleted=%v", err, fakeClient.deleted)
	}
}

func TestIntegrationConnectorResolvesProviderConfigWithFakeClient(t *testing.T) {
	ctx := context.Background()
	const creds = `{"url":"https://ha.example.test","token":"connect-secret-token","timeout":"5s"}`
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "ha-creds", Namespace: "crossplane-system"},
		Data:       map[string][]byte{"credentials": []byte(creds)},
	}
	pc := &v1alpha1.ProviderConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "default", Namespace: "crossplane-system"},
		Spec: v1alpha1.ProviderConfigSpec{Credentials: v1alpha1.ProviderCredentials{
			Source: xpv1.CredentialsSourceSecret,
			CommonCredentialSelectors: xpv1.CommonCredentialSelectors{
				SecretRef: &xpv1.SecretKeySelector{
					SecretReference: xpv1.SecretReference{Name: "ha-creds", Namespace: "crossplane-system"},
					Key:             "credentials",
				},
			},
		}},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret, pc).Build()
	cr := &v1alpha1.Integration{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo", Namespace: "crossplane-system", UID: "uid-1",
		},
		Spec: v1alpha1.IntegrationSpec{
			ManagedResourceSpec: xpv2.ManagedResourceSpec{
				ProviderConfigReference: &xpv1.ProviderConfigReference{Kind: "ProviderConfig", Name: "default"},
			},
			ForProvider: v1alpha1.IntegrationParameters{Domain: "demo"},
		},
	}
	cr.SetGroupVersionKind(v1alpha1.IntegrationGroupVersionKind)

	conn := &connector{
		kube:  kube,
		usage: resource.NewProviderConfigUsageTracker(kube, &v1alpha1.ProviderConfigUsage{}),
	}
	ec, err := conn.Connect(ctx, cr)
	if err != nil {
		t.Fatalf("Connect() error: %v", err)
	}
	ext, ok := ec.(*external)
	if !ok || ext.client == nil {
		t.Fatalf("Connect() returned %T, want *external with client", ec)
	}
	usage := &v1alpha1.ProviderConfigUsageList{}
	if err := kube.List(ctx, usage, client.InNamespace("crossplane-system")); err != nil {
		t.Fatalf("list usage: %v", err)
	}
	if len(usage.Items) != 1 {
		t.Fatalf("ProviderConfigUsage count = %d, want 1", len(usage.Items))
	}
	if usage.Items[0].ProviderConfigReference.Name != "default" || usage.Items[0].ProviderConfigReference.Kind != "ProviderConfig" {
		t.Errorf("usage providerConfigRef = %+v", usage.Items[0].ProviderConfigReference)
	}
}

func boolPtr(b bool) *bool { return &b }
