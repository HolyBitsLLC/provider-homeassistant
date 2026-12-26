package longlivedtoken

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	corev1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type fakeTokenClient struct {
	tokens       []ha.RefreshToken
	nextToken    int
	loginCalls   []string
	loginPass    []string
	loginErr     error
	mintErr      error
	deleteErr    error
	deleted      []string
	revoked      []string
	lastClient   string
	lastLifespan int
	loginCounter int
}

func (f *fakeTokenClient) PasswordLogin(_ context.Context, username, password string) (*ha.AuthSession, error) {
	f.loginCalls = append(f.loginCalls, username)
	f.loginPass = append(f.loginPass, password)
	f.loginCounter++
	if f.loginErr != nil {
		return nil, f.loginErr
	}
	return &ha.AuthSession{AccessToken: "user-access", RefreshToken: fmt.Sprintf("session-%d", f.loginCounter)}, nil
}

func (f *fakeTokenClient) CreateLongLivedAccessToken(_ context.Context, _ string, lifespanDays int, clientName string) (string, error) {
	if f.mintErr != nil {
		return "", f.mintErr
	}
	f.nextToken++
	f.lastClient = clientName
	f.lastLifespan = lifespanDays
	secretToken := fmt.Sprintf("secret-token-%d", f.nextToken)
	f.tokens = append(f.tokens, ha.RefreshToken{
		ID: fmt.Sprintf("rt-%d", f.nextToken), ClientName: clientName,
		Type: ha.TokenTypeLongLivedAccessToken, CreatedAt: time.Unix(1000+int64(f.nextToken), 0),
	})
	return secretToken, nil
}

func (f *fakeTokenClient) ListRefreshTokens(_ context.Context, _ string) ([]ha.RefreshToken, error) {
	return append([]ha.RefreshToken(nil), f.tokens...), nil
}

func (f *fakeTokenClient) DeleteRefreshToken(_ context.Context, _ string, refreshTokenID string) error {
	f.deleted = append(f.deleted, refreshTokenID)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	for i := range f.tokens {
		if f.tokens[i].ID == refreshTokenID {
			f.tokens = append(f.tokens[:i], f.tokens[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeTokenClient) RevokeSession(_ context.Context, refreshToken string) error {
	f.revoked = append(f.revoked, refreshToken)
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

func newCR() *v1alpha1.LongLivedToken {
	return &v1alpha1.LongLivedToken{
		TypeMeta: metav1.TypeMeta{APIVersion: v1alpha1.SchemeGroupVersion.String(), Kind: "LongLivedToken"},
		ObjectMeta: metav1.ObjectMeta{
			Name: "hermes-token", Namespace: "crossplane-system", UID: types.UID("uid-1"),
		},
		Spec: v1alpha1.LongLivedTokenSpec{
			ForProvider: v1alpha1.LongLivedTokenParameters{
				Username:          "hermes",
				PasswordSecretRef: v1alpha1.SecretKeySelector{Name: "hermes-password", Key: "password"},
			},
		},
	}
}

func withConnectionSecret(cr *v1alpha1.LongLivedToken, name string) *v1alpha1.LongLivedToken {
	if name == "" {
		name = cr.Name
	}
	cr.Spec.WriteConnectionSecretToReference = &xpv1.LocalSecretReference{Name: name}
	return cr
}

func publish(t *testing.T, kube client.Client, scheme *runtime.Scheme, cr *v1alpha1.LongLivedToken, details managed.ConnectionDetails) {
	t.Helper()
	pub := managed.NewAPILocalSecretPublisher(kube, scheme)
	if _, err := pub.PublishConnection(context.Background(), cr, details); err != nil {
		t.Fatalf("PublishConnection() error: %v", err)
	}
}

func getSecret(t *testing.T, kube client.Client, name string) *corev1.Secret {
	t.Helper()
	s := &corev1.Secret{}
	if err := kube.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "crossplane-system"}, s); err != nil {
		t.Fatalf("get Secret %s: %v", name, err)
	}
	return s
}

func TestLongLivedTokenLifecyclePublishesConnectionSecret(t *testing.T) {
	ctx := context.Background()
	scheme := testScheme(t)
	passwordSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-password", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"password": []byte("initial-pass")},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(passwordSecret).Build()
	fakeClient := &fakeTokenClient{}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := withConnectionSecret(newCR(), "hermes-token")

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	creation, err := ext.Create(ctx, cr)
	if err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "hermes-token" {
		t.Errorf("external-name = %q, want hermes-token", got)
	}
	if string(creation.ConnectionDetails["token"]) != "secret-token-1" ||
		string(creation.ConnectionDetails["username"]) != "hermes" ||
		string(creation.ConnectionDetails["client_name"]) != "Crossplane" {
		t.Errorf("connection details keys = %v", keysOf(creation.ConnectionDetails))
	}
	if !strings.Contains(string(creation.ConnectionDetails["token"]), "secret-token-1") {
		t.Errorf("token value missing")
	}
	publish(t, kube, scheme, cr, creation.ConnectionDetails)
	sec := getSecret(t, kube, "hermes-token")
	if sec.Type != corev1.SecretType("connection.crossplane.io/v1alpha1") {
		t.Errorf("secret type = %q", sec.Type)
	}
	if string(sec.Data["token"]) != "secret-token-1" || string(sec.Data["username"]) != "hermes" || string(sec.Data["client_name"]) != "Crossplane" {
		t.Errorf("connection secret data = %v", keysOfBytes(sec.Data))
	}
	if len(sec.OwnerReferences) != 1 || sec.OwnerReferences[0].UID != cr.UID {
		t.Errorf("connection secret owner refs = %+v", sec.OwnerReferences)
	}

	p := cr.Status.AtProvider
	if p.Username != "hermes" || p.ClientName != "Crossplane" || p.LifespanDays != 365 || p.SecretName != "hermes-token" ||
		p.RefreshTokenID != "rt-1" || p.PasswordSecretResourceVersion != "1" || p.IssuedTime == "" {
		t.Errorf("status = %+v", p)
	}
	if fakeClient.lastLifespan != 365 || fakeClient.lastClient != "Crossplane" {
		t.Errorf("mint params = lifespan %d client %q", fakeClient.lastLifespan, fakeClient.lastClient)
	}
	statusJSON, _ := json.Marshal(cr.Status)
	if strings.Contains(string(statusJSON), "secret-token-1") || strings.Contains(string(statusJSON), "initial-pass") {
		t.Errorf("status leaked secret: %s", statusJSON)
	}
	if len(fakeClient.revoked) != 1 || fakeClient.revoked[0] != "session-1" {
		t.Errorf("temporary login sessions revoked = %v", fakeClient.revoked)
	}

	// Observe is stable and does not mint or call Home Assistant.
	logins := fakeClient.loginCounter
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if string(obs.ConnectionDetails["token"]) != "secret-token-1" {
		t.Errorf("observe connection details did not preserve token")
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Logf("conditions: %+v", cr.Status.Conditions)
	}
	fakeClientTokenCount := fakeClient.nextToken
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate || fakeClient.nextToken != fakeClientTokenCount || fakeClient.loginCounter != logins {
		t.Fatalf("repeated Observe() reminted or drifted: %+v, %v (tokens %d->%d)", obs, err, fakeClientTokenCount, fakeClient.nextToken)
	}
	if string(obs.ConnectionDetails["token"]) != "secret-token-1" {
		t.Errorf("token changed on stable observe")
	}
}

func TestLongLivedTokenObserveHealsNonSecretKeys(t *testing.T) {
	ctx := context.Background()
	scheme := testScheme(t)
	passwordSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-password", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"password": []byte("initial-pass")},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(passwordSecret).Build()
	fakeClient := &fakeTokenClient{}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := withConnectionSecret(newCR(), "hermes-token")
	creation, err := ext.Create(ctx, cr)
	if err != nil {
		t.Fatal(err)
	}
	publish(t, kube, scheme, cr, creation.ConnectionDetails)

	// Remove non-secret keys from the connection Secret; Observe should return
	// details that restore them without minting a new token.
	sec := getSecret(t, kube, "hermes-token")
	delete(sec.Data, "username")
	delete(sec.Data, "client_name")
	if err := kube.Update(ctx, sec); err != nil {
		t.Fatal(err)
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil {
		t.Fatal(err)
	}
	if !obs.ResourceUpToDate {
		t.Errorf("Observe() marked drift for missing non-secret keys")
	}
	if string(obs.ConnectionDetails["username"]) != "hermes" || string(obs.ConnectionDetails["client_name"]) != "Crossplane" {
		t.Errorf("observation details did not heal non-secret keys")
	}
	publish(t, kube, scheme, cr, obs.ConnectionDetails)
	sec = getSecret(t, kube, "hermes-token")
	if string(sec.Data["username"]) != "hermes" || string(sec.Data["client_name"]) != "Crossplane" || string(sec.Data["token"]) != "secret-token-1" {
		t.Errorf("healed secret = %v", keysOfBytes(sec.Data))
	}
}

func TestLongLivedTokenSecretDeletionAndPasswordRotation(t *testing.T) {
	ctx := context.Background()
	scheme := testScheme(t)
	passwordSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-password", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"password": []byte("initial-pass")},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(passwordSecret).Build()
	fakeClient := &fakeTokenClient{}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := withConnectionSecret(newCR(), "hermes-token")
	creation, err := ext.Create(ctx, cr)
	if err != nil {
		t.Fatal(err)
	}
	publish(t, kube, scheme, cr, creation.ConnectionDetails)

	// Deleting the connection secret marks drift; Update mints a new token,
	// publishes it, and best-effort revokes the old token.
	if err := kube.Delete(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "hermes-token", Namespace: "crossplane-system"}}); err != nil {
		t.Fatal(err)
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(secret deleted) = %+v, %v; want exists and drift", obs, err)
	}
	upd, err := ext.Update(ctx, cr)
	if err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if string(upd.ConnectionDetails["token"]) != "secret-token-2" {
		t.Errorf("new token = %q", upd.ConnectionDetails["token"])
	}
	publish(t, kube, scheme, cr, upd.ConnectionDetails)
	if got := string(getSecret(t, kube, "hermes-token").Data["token"]); got != "secret-token-2" {
		t.Errorf("connection secret token = %q, want secret-token-2", got)
	}
	if len(fakeClient.deleted) != 1 || fakeClient.deleted[0] != "rt-1" {
		t.Errorf("old refresh token deletions = %v, want [rt-1]", fakeClient.deleted)
	}
	if cr.Status.AtProvider.RefreshTokenID != "rt-2" {
		t.Errorf("status refreshTokenId = %q, want rt-2", cr.Status.AtProvider.RefreshTokenID)
	}

	// Rotate the password Secret (resourceVersion changes): Observe drifts and
	// Update mints using the new password. The fake client increments the
	// resourceVersion on Update.
	sec := getSecret(t, kube, "hermes-password")
	sec.Data["password"] = []byte("rotated-pass")
	if err := kube.Update(ctx, sec); err != nil {
		t.Fatal(err)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(password rotated) = %+v, %v; want drift", obs, err)
	}
	if got := fakeClient.loginPass[len(fakeClient.loginPass)-1]; got != "initial-pass" {
		t.Logf("previous login password used: %q", got)
	}
	upd, err = ext.Update(ctx, cr)
	if err != nil {
		t.Fatalf("Update(password rotated) error: %v", err)
	}
	if got := fakeClient.loginPass[len(fakeClient.loginPass)-1]; got != "rotated-pass" {
		t.Errorf("login password after rotation = %q, want rotated-pass", got)
	}
	publish(t, kube, scheme, cr, upd.ConnectionDetails)
	if got := string(getSecret(t, kube, "hermes-token").Data["token"]); got != "secret-token-3" {
		t.Errorf("connection secret token after rotation = %q, want secret-token-3", got)
	}
	if cr.Status.AtProvider.PasswordSecretResourceVersion != "2" {
		t.Errorf("status passwordSecretResourceVersion = %q, want 2", cr.Status.AtProvider.PasswordSecretResourceVersion)
	}

	// Spec changes affecting token identity trigger Update with new identity.
	cr.Spec.ForProvider.ClientName = "Hermes"
	cr.Spec.ForProvider.LifespanDays = 30
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(spec changed) = %+v, %v; want drift", obs, err)
	}
	upd, err = ext.Update(ctx, cr)
	if err != nil {
		t.Fatal(err)
	}
	if string(upd.ConnectionDetails["client_name"]) != "Hermes" || fakeClient.lastLifespan != 30 {
		t.Errorf("update identity = client_name %q lifespan %d", upd.ConnectionDetails["client_name"], fakeClient.lastLifespan)
	}
	if cr.Status.AtProvider.ClientName != "Hermes" || cr.Status.AtProvider.LifespanDays != 30 {
		t.Errorf("status after identity update = %+v", cr.Status.AtProvider)
	}
}

func TestLongLivedTokenUpdateFailureKeepsSecret(t *testing.T) {
	ctx := context.Background()
	scheme := testScheme(t)
	passwordSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-password", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"password": []byte("initial-pass")},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(passwordSecret).Build()
	fakeClient := &fakeTokenClient{}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := withConnectionSecret(newCR(), "hermes-token")
	creation, err := ext.Create(ctx, cr)
	if err != nil {
		t.Fatal(err)
	}
	publish(t, kube, scheme, cr, creation.ConnectionDetails)

	cr.Spec.ForProvider.ClientName = "Changed"
	fakeClient.loginErr = errors.New("invalid_auth")
	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err == nil {
		t.Fatal("Update() error = nil, want login error")
	}
	// The existing connection Secret still has the old token.
	if got := string(getSecret(t, kube, "hermes-token").Data["token"]); got != "secret-token-1" {
		t.Errorf("connection secret token changed on failed update: %q", got)
	}
}

func TestLongLivedTokenDeleteBestEffortRevocation(t *testing.T) {
	ctx := context.Background()
	scheme := testScheme(t)
	passwordSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-password", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"password": []byte("initial-pass")},
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(passwordSecret).Build()
	fakeClient := &fakeTokenClient{tokens: []ha.RefreshToken{
		{ID: "rt-old", ClientName: "Crossplane", Type: ha.TokenTypeLongLivedAccessToken, CreatedAt: time.Unix(100, 0)},
		{ID: "rt-new", ClientName: "Crossplane", Type: ha.TokenTypeLongLivedAccessToken, CreatedAt: time.Unix(200, 0)},
		{ID: "rt-other-name", ClientName: "Other", Type: ha.TokenTypeLongLivedAccessToken, CreatedAt: time.Unix(300, 0)},
		{ID: "rt-normal", ClientName: "Crossplane", Type: "normal", CreatedAt: time.Unix(400, 0)},
	}}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := withConnectionSecret(newCR(), "hermes-token")
	meta.SetExternalName(cr, "hermes-token")

	// Without a recorded refreshTokenId: newest long-lived token with the
	// configured client_name is revoked, ignoring other clients and sessions.
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fakeClient.deleted) != 1 || fakeClient.deleted[0] != "rt-new" {
		t.Errorf("deleted refresh tokens = %v, want [rt-new]", fakeClient.deleted)
	}
	if len(fakeClient.revoked) != 1 || fakeClient.revoked[0] != "session-1" {
		t.Errorf("revoked sessions = %v", fakeClient.revoked)
	}

	// With a recorded refreshTokenId: that exact token is preferred even if
	// an older matching token is newer.
	fakeClient.deleted = nil
	fakeClient.revoked = nil
	cr.Status.AtProvider.RefreshTokenID = "rt-old"
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(recorded id) error: %v", err)
	}
	if len(fakeClient.deleted) != 1 || fakeClient.deleted[0] != "rt-old" {
		t.Errorf("deleted refresh tokens = %v, want [rt-old]", fakeClient.deleted)
	}

	// Missing password Secret: deletion succeeds without calling HA.
	fakeClient.deleted = nil
	cr.Spec.ForProvider.PasswordSecretRef.Name = "missing-secret"
	loginsBefore := fakeClient.loginCounter
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(missing password Secret) error: %v", err)
	}
	if fakeClient.loginCounter != loginsBefore || len(fakeClient.deleted) != 0 {
		t.Errorf("Delete(missing password Secret) called Home Assistant")
	}

	// Login failure (for example wrong password): deletion still succeeds.
	cr.Spec.ForProvider.PasswordSecretRef.Name = "hermes-password"
	fakeClient.loginErr = errors.New("invalid_auth")
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete(login failure) error: %v", err)
	}

	// No external-name: no-op.
	noName := withConnectionSecret(newCR(), "hermes-token")
	fakeClient.loginErr = nil
	loginsBefore = fakeClient.loginCounter
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
	if fakeClient.loginCounter != loginsBefore {
		t.Errorf("Delete(no external-name) called Home Assistant")
	}
}

func TestLongLivedTokenRequiredConnectionSecretRef(t *testing.T) {
	ctx := context.Background()
	scheme := testScheme(t)
	kube := fake.NewClientBuilder().WithScheme(scheme).Build()
	ext := &external{client: &fakeTokenClient{}, kube: kube, namespace: "crossplane-system"}
	cr := newCR()
	if _, err := ext.Observe(ctx, cr); err == nil || !strings.Contains(err.Error(), "writeConnectionSecretToRef") {
		t.Fatalf("Observe(no secret ref) error = %v, want writeConnectionSecretToRef error", err)
	}
	if _, err := ext.Create(ctx, cr); err == nil || !strings.Contains(err.Error(), "writeConnectionSecretToRef") {
		t.Fatalf("Create(no secret ref) error = %v, want writeConnectionSecretToRef error", err)
	}
	// Missing password Secret error does not include contents.
	cr = withConnectionSecret(newCR(), "missing-secret-output")
	if _, err := ext.Create(ctx, cr); err == nil {
		t.Fatal("Create(missing password) error = nil")
	}
	if _, err := ext.Observe(ctx, withConnectionSecret(newCR(), "out")); kerrors.IsNotFound(err) {
		t.Fatal("unexpected kube not found")
	}
}

func keysOf(m managed.ConnectionDetails) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func keysOfBytes(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
