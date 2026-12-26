package integrationsubentry

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
	"github.com/holybitsllc/provider-homeassistant/internal/steps"
)

type fakeSubentryClient struct {
	subentries   map[string][]ha.ConfigSubentry
	outcome      ha.SubentryFlowOutcome
	newSubentry  *ha.ConfigSubentry
	listErr      error
	listAfterErr bool
	runErr       error
	updateErr    error
	deleteErr    error
	runSteps     []map[string]map[string]any
	runCalls     int
	listCalls    int
	titleUpdates []string
	deleted      []string
}

func (f *fakeSubentryClient) ListConfigSubentries(_ context.Context, entryID string) ([]ha.ConfigSubentry, error) {
	f.listCalls++
	if f.listCalls > 2 && f.listAfterErr {
		return nil, errors.New("list after boom")
	}
	if f.listErr != nil {
		return nil, f.listErr
	}
	subs, ok := f.subentries[entryID]
	if !ok {
		return nil, ha.ErrNotFound
	}
	return append([]ha.ConfigSubentry(nil), subs...), nil
}

func (f *fakeSubentryClient) UpdateConfigSubentryTitle(_ context.Context, entryID, subentryID, title string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.titleUpdates = append(f.titleUpdates, entryID+"/"+subentryID+":"+title)
	for i := range f.subentries[entryID] {
		if f.subentries[entryID][i].SubentryID == subentryID {
			f.subentries[entryID][i].Title = title
		}
	}
	return nil
}

func (f *fakeSubentryClient) DeleteConfigSubentry(_ context.Context, entryID, subentryID string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, entryID+"/"+subentryID)
	subs := f.subentries[entryID]
	for i := range subs {
		if subs[i].SubentryID == subentryID {
			f.subentries[entryID] = append(subs[:i], subs[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeSubentryClient) RunSubentryFlow(_ context.Context, entryID, subentryType string, s map[string]map[string]any) (ha.SubentryFlowOutcome, error) {
	f.runCalls++
	f.runSteps = append(f.runSteps, s)
	if f.runErr != nil {
		return ha.SubentryFlowOutcome{}, f.runErr
	}
	if f.newSubentry != nil {
		sub := *f.newSubentry
		f.subentries[entryID] = append(f.subentries[entryID], sub)
	}
	return f.outcome, nil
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

func strPtr(s string) *string { return &s }

func newSubentryCR(stepsMap map[string]apiextensionsv1.JSON) *v1alpha1.IntegrationSubentry {
	return &v1alpha1.IntegrationSubentry{
		ObjectMeta: metav1.ObjectMeta{Name: "attic-sensor", Namespace: "crossplane-system"},
		Spec: v1alpha1.IntegrationSubentrySpec{ForProvider: v1alpha1.IntegrationSubentryParameters{
			EntryID: "entry-1", SubentryType: "sensor", Steps: stepsMap,
		}},
	}
}

func TestIntegrationSubentryCreateWithSensitiveStepsAndTitleUpdate(t *testing.T) {
	ctx := context.Background()
	const (
		secretToken = "subentry-secret-token-value"
		secretHost  = "subentry-secret-host"
	)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "subentry-steps", Namespace: "crossplane-system"},
		Data:       map[string][]byte{"steps": []byte(`{"user":{"token":"` + secretToken + `","host":"` + secretHost + `"}}`)},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret).Build()
	uid := "attic-1"
	fakeClient := &fakeSubentryClient{
		subentries:  map[string][]ha.ConfigSubentry{"entry-1": {}},
		outcome:     ha.SubentryFlowOutcome{Title: "Attic", UniqueID: &uid},
		newSubentry: &ha.ConfigSubentry{SubentryID: "sub-1", SubentryType: "sensor", Title: "Attic", UniqueID: &uid},
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := newSubentryCR(map[string]apiextensionsv1.JSON{"user": raw(`{"host":"spec-host","port":8123}`)})
	cr.Spec.ForProvider.SensitiveStepsSecretRef = &v1alpha1.SecretKeySelector{Name: "subentry-steps", Key: "steps"}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := cr.Annotations["crossplane.io/external-name"]; got != "entry-1/sub-1" {
		t.Errorf("external-name = %q, want entry-1/sub-1", got)
	}
	if fakeClient.runCalls != 1 {
		t.Fatalf("RunSubentryFlow calls = %d, want 1", fakeClient.runCalls)
	}
	userStep := fakeClient.runSteps[0]["user"]
	if userStep["host"] != secretHost || userStep["token"] != secretToken || userStep["port"] != float64(8123) {
		t.Errorf("merged steps = %v", userStep)
	}
	p := cr.Status.AtProvider
	if p.EntryID != "entry-1" || p.SubentryID != "sub-1" || p.SubentryType != "sensor" || p.Title != "Attic" || p.UniqueID != "attic-1" || p.StepsHash != steps.Hash(cr.Spec.ForProvider.Steps) {
		t.Errorf("status = %+v", p)
	}
	statusJSON, _ := json.Marshal(cr.Status)
	for _, leaked := range []string{secretToken, secretHost} {
		if strings.Contains(string(statusJSON), leaked) {
			t.Errorf("status leaked %q: %s", leaked, statusJSON)
		}
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	// Title is unmanaged when omitted.
	if len(fakeClient.titleUpdates) != 0 {
		t.Errorf("unexpected title updates when title omitted")
	}

	cr.Spec.ForProvider.Title = strPtr("Attic Sensor")
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(title drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fakeClient.titleUpdates) != 1 || fakeClient.titleUpdates[0] != "entry-1/sub-1:Attic Sensor" {
		t.Errorf("title updates = %v", fakeClient.titleUpdates)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after title update) = %+v, %v; want up to date", obs, err)
	}

	// Steps are create-time only: changing spec steps is an error, not an update.
	cr.Spec.ForProvider.Steps = map[string]apiextensionsv1.JSON{"user": raw(`{"host":"changed"}`)}
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "steps changed") {
		t.Fatalf("Observe(steps changed) error = %v, want steps changed error", err)
	}
	if _, err := ext.Update(ctx, cr); err == nil || !strings.Contains(err.Error(), "steps changed") {
		t.Fatalf("Update(steps changed) error = %v, want steps changed error", err)
	}
}

func TestIntegrationSubentryAdoptionAndErrors(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	uid := "existing-uid"
	fakeClient := &fakeSubentryClient{
		subentries: map[string][]ha.ConfigSubentry{"entry-1": {
			{SubentryID: "sub-existing", SubentryType: "sensor", Title: "Attic", UniqueID: &uid},
		}},
	}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := newSubentryCR(nil)
	cr.Annotations = map[string]string{"crossplane.io/external-name": "entry-1/sub-existing"}

	// Adoption records the current steps hash as baseline.
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists and up to date", obs, err)
	}
	if cr.Status.AtProvider.StepsHash == "" || cr.Status.AtProvider.SubentryID != "sub-existing" {
		t.Errorf("adoption status = %+v", cr.Status.AtProvider)
	}
	cr.Spec.ForProvider.Steps = map[string]apiextensionsv1.JSON{"user": raw(`{}`)}
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "steps changed") {
		t.Fatalf("Observe(steps changed after adopt) error = %v", err)
	}

	// External-name format and immutable entryId/subentryType checks.
	for _, tc := range []struct {
		name    string
		extName string
		want    string
	}{
		{"malformed", "no-slash", "must have the form"},
		{"wrong entry", "entry-2/sub-existing", "entryId is immutable"},
	} {
		c := newSubentryCR(nil)
		c.Annotations = map[string]string{"crossplane.io/external-name": tc.extName}
		if _, err := ext.Observe(ctx, c); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Observe(%s) error = %v, want %q", tc.name, err, tc.want)
		}
	}
	typeMismatch := newSubentryCR(nil)
	typeMismatch.Spec.ForProvider.SubentryType = "other"
	typeMismatch.Annotations = map[string]string{"crossplane.io/external-name": "entry-1/sub-existing"}
	if _, err := ext.Observe(ctx, typeMismatch); err == nil || !strings.Contains(err.Error(), "subentryType is immutable") {
		t.Fatalf("Observe(type mismatch) error = %v", err)
	}

	// Missing subentry reports not exists so Create can replace/adopt it.
	missing := newSubentryCR(nil)
	missing.Annotations = map[string]string{"crossplane.io/external-name": "entry-1/sub-missing"}
	obs, err = ext.Observe(ctx, missing)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(missing subentry) = %+v, %v; want not exists", obs, err)
	}

	// Missing config entry from WS list means the subentry does not exist.
	noEntry := newSubentryCR(nil)
	noEntry.Spec.ForProvider.EntryID = "entry-missing"
	noEntry.Annotations = map[string]string{"crossplane.io/external-name": "entry-missing/sub-1"}
	if obs, err := ext.Observe(ctx, noEntry); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(missing entry) = %+v, %v; want not exists", obs, err)
	}

	// Secret value handling errors never leak contents.
	const badSecret = "bad-secret-contents-xyz"
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "bad", Namespace: "crossplane-system"},
		Data:       map[string][]byte{"steps": []byte(badSecret)},
	}
	kubeBad := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret).Build()
	extBad := &external{client: fakeClient, kube: kubeBad, namespace: "crossplane-system"}
	badCR := newSubentryCR(nil)
	badCR.Spec.ForProvider.SensitiveStepsSecretRef = &v1alpha1.SecretKeySelector{Name: "bad", Key: "steps"}
	if _, err := extBad.Create(ctx, badCR); err == nil {
		t.Fatal("Create(malformed sensitive steps) error = nil")
	} else if strings.Contains(err.Error(), badSecret) {
		t.Errorf("error leaked secret contents: %v", err)
	}

	// Create flow error and unable-to-identify-new-subentry errors.
	fakeFlow := &fakeSubentryClient{
		subentries: map[string][]ha.ConfigSubentry{"entry-1": {}},
		runErr:     errors.New("flow boom"),
	}
	extFlow := &external{client: fakeFlow, kube: kube, namespace: "crossplane-system"}
	fresh := newSubentryCR(nil)
	if _, err := extFlow.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "cannot create sensor subentry") {
		t.Fatalf("Create(flow error) = %v", err)
	}
	fakeNoNew := &fakeSubentryClient{
		subentries:  map[string][]ha.ConfigSubentry{"entry-1": {}},
		newSubentry: nil,
	}
	extNoNew := &external{client: fakeNoNew, kube: kube, namespace: "crossplane-system"}
	if _, err := extNoNew.Create(ctx, newSubentryCR(nil)); err == nil || !strings.Contains(err.Error(), "did not appear") {
		t.Fatalf("Create(no new subentry) = %v", err)
	}

	// Two new subentries with same type and no distinguishing title/unique id.
	fakeAmbig := &fakeSubentryClient{
		subentries: map[string][]ha.ConfigSubentry{"entry-1": {}},
		newSubentry: &ha.ConfigSubentry{
			SubentryID: "sub-a", SubentryType: "sensor", Title: "A",
		},
	}
	// Make RunSubentryFlow append a second candidate of the same type.
	extAmbig := &external{client: &twoCandidateClient{fakeAmbig}, kube: kube, namespace: "crossplane-system"}
	if _, err := extAmbig.Create(ctx, newSubentryCR(nil)); err == nil || !strings.Contains(err.Error(), "multiple new subentries") {
		t.Fatalf("Create(ambiguous) = %v", err)
	}

	// Delete and update error paths.
	fakeClient.deleteErr = nil
	fakeClient.updateErr = errors.New("title boom")
	upd := newSubentryCR(nil)
	upd.Annotations = map[string]string{"crossplane.io/external-name": "entry-1/sub-existing"}
	upd.Status.AtProvider.Title = "Old"
	upd.Spec.ForProvider.Title = strPtr("New")
	if _, err := ext.Update(ctx, upd); err == nil || !strings.Contains(err.Error(), "cannot update") {
		t.Fatalf("Update(title error) = %v", err)
	}
	if _, err := ext.Delete(ctx, upd); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fakeClient.deleted) != 1 || fakeClient.deleted[0] != "entry-1/sub-existing" {
		t.Errorf("deleted = %v", fakeClient.deleted)
	}
	noExt := newSubentryCR(nil)
	if _, err := ext.Delete(ctx, noExt); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
	fakeClient.deleteErr = errors.New("delete boom")
	if _, err := ext.Delete(ctx, upd); err == nil || !strings.Contains(err.Error(), "cannot delete") {
		t.Fatalf("Delete(error) = %v", err)
	}
}

type twoCandidateClient struct {
	*fakeSubentryClient
}

func (f *twoCandidateClient) RunSubentryFlow(ctx context.Context, entryID, subentryType string, s map[string]map[string]any) (ha.SubentryFlowOutcome, error) {
	f.runCalls++
	f.runSteps = append(f.runSteps, s)
	f.subentries[entryID] = append(f.subentries[entryID],
		ha.ConfigSubentry{SubentryID: "sub-x", SubentryType: subentryType, Title: "X"},
		ha.ConfigSubentry{SubentryID: "sub-y", SubentryType: subentryType, Title: "Y"},
	)
	return ha.SubentryFlowOutcome{}, nil
}
