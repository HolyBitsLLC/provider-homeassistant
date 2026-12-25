package providerconfig

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
)

const testCredsJSON = `{"url":"https://ha.example.test","token":"tok-123","timeout":"5s"}`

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

func TestExtractCredentialsSecret(t *testing.T) {
	ctx := context.Background()
	s := testScheme(t)
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "ha-creds", Namespace: "crossplane-system", ResourceVersion: "42"},
		Data:       map[string][]byte{"credentials": []byte(testCredsJSON)},
	}
	pc := &v1alpha1.ProviderConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "default", Namespace: "crossplane-system"},
		Spec: v1alpha1.ProviderConfigSpec{Credentials: v1alpha1.ProviderCredentials{
			Source: xpv1.CredentialsSourceSecret,
			CommonCredentialSelectors: xpv1.CommonCredentialSelectors{
				SecretRef: &xpv1.SecretKeySelector{
					SecretReference: xpv1.SecretReference{Name: "ha-creds"},
					Key:             "credentials",
				},
			},
		}},
	}
	cpc := &v1alpha1.ClusterProviderConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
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
	cpcNoNS := &v1alpha1.ClusterProviderConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster-nons"},
		Spec: v1alpha1.ProviderConfigSpec{Credentials: v1alpha1.ProviderCredentials{
			Source: xpv1.CredentialsSourceSecret,
			CommonCredentialSelectors: xpv1.CommonCredentialSelectors{
				SecretRef: &xpv1.SecretKeySelector{
					SecretReference: xpv1.SecretReference{Name: "ha-creds"},
					Key:             "credentials",
				},
			},
		}},
	}
	kube := fake.NewClientBuilder().WithScheme(s).WithObjects(secret, pc, cpc, cpcNoNS).Build()

	// Namespaced ProviderConfig defaults the Secret namespace to the MR namespace.
	ref := &xpv1.ProviderConfigReference{Kind: "ProviderConfig", Name: "default"}
	data, err := ExtractCredentials(ctx, kube, ref, "crossplane-system")
	if err != nil {
		t.Fatalf("ExtractCredentials(named) error: %v", err)
	}
	if string(data) != testCredsJSON {
		t.Errorf("credentials = %q", data)
	}
	client, err := NewClient(ctx, kube, ref, "crossplane-system")
	if err != nil {
		t.Fatalf("NewClient(named) error: %v", err)
	}
	if client.Config().Token != "tok-123" {
		t.Errorf("client token not parsed")
	}

	// ClusterProviderConfig, both explicit kind and empty kind defaulting to cluster.
	for _, kind := range []string{"ClusterProviderConfig", ""} {
		ref := &xpv1.ProviderConfigReference{Kind: kind, Name: "cluster"}
		data, err := ExtractCredentials(ctx, kube, ref, "crossplane-system")
		if err != nil {
			t.Fatalf("ExtractCredentials(cluster kind=%q) error: %v", kind, err)
		}
		if string(data) != testCredsJSON {
			t.Errorf("credentials = %q", data)
		}
	}

	// ClusterProviderConfig must name the Secret namespace explicitly.
	if _, err := ExtractCredentials(ctx, kube, &xpv1.ProviderConfigReference{Kind: "ClusterProviderConfig", Name: "cluster-nons"}, "crossplane-system"); err == nil || !strings.Contains(err.Error(), "namespace is required") {
		t.Errorf("cluster without namespace error = %v, want namespace required", err)
	}

	// ReadSecretKey and SecretResourceVersion respect the default namespace.
	refSecret := &v1alpha1.SecretKeySelector{Name: "ha-creds", Key: "credentials"}
	val, rv, err := ReadSecretKey(ctx, kube, "crossplane-system", refSecret)
	if err != nil || string(val) != testCredsJSON || rv != "42" {
		t.Fatalf("ReadSecretKey() = %q, %q, %v", val, rv, err)
	}
	gotRV, err := SecretResourceVersion(ctx, kube, "crossplane-system", refSecret)
	if err != nil || gotRV != "42" {
		t.Fatalf("SecretResourceVersion() = %q, %v", gotRV, err)
	}
	if _, _, err := ReadSecretKey(ctx, kube, "crossplane-system", &v1alpha1.SecretKeySelector{Name: "ha-creds", Key: "missing"}); err == nil {
		t.Errorf("ReadSecretKey(missing key) error = nil")
	}
}

func TestExtractCredentialsFilesystem(t *testing.T) {
	ctx := context.Background()
	s := testScheme(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.json")
	if err := os.WriteFile(path, []byte(testCredsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	pc := &v1alpha1.ProviderConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "fs", Namespace: "crossplane-system"},
		Spec: v1alpha1.ProviderConfigSpec{Credentials: v1alpha1.ProviderCredentials{
			Source: xpv1.CredentialsSourceFilesystem,
			CommonCredentialSelectors: xpv1.CommonCredentialSelectors{
				Fs: &xpv1.FsSelector{Path: path},
			},
		}},
	}
	kube := fake.NewClientBuilder().WithScheme(s).WithObjects(pc).Build()
	ref := &xpv1.ProviderConfigReference{Kind: "ProviderConfig", Name: "fs"}
	data, err := ExtractCredentials(ctx, kube, ref, "crossplane-system")
	if err != nil {
		t.Fatalf("ExtractCredentials(fs) error: %v", err)
	}
	if string(data) != testCredsJSON {
		t.Errorf("credentials = %q", data)
	}
	cl, err := NewClient(ctx, kube, ref, "crossplane-system")
	if err != nil || cl.Config().URL != "https://ha.example.test" {
		t.Fatalf("NewClient(fs) = %v, %v", cl, err)
	}
}

func TestExtractCredentialsErrors(t *testing.T) {
	ctx := context.Background()
	s := testScheme(t)
	pc := &v1alpha1.ProviderConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "env", Namespace: "crossplane-system"},
		Spec: v1alpha1.ProviderConfigSpec{Credentials: v1alpha1.ProviderCredentials{
			Source: xpv1.CredentialsSourceEnvironment,
		}},
	}
	kube := fake.NewClientBuilder().WithScheme(s).WithObjects(pc).Build()

	cases := []struct {
		name string
		ref  *xpv1.ProviderConfigReference
		want string
	}{
		{"nil ref", nil, "providerConfigRef is required"},
		{"bad kind", &xpv1.ProviderConfigReference{Kind: "Other", Name: "x"}, "unsupported provider config kind"},
		{"missing pc", &xpv1.ProviderConfigReference{Kind: "ProviderConfig", Name: "missing"}, "cannot get ProviderConfig"},
		{"missing cpc", &xpv1.ProviderConfigReference{Kind: "ClusterProviderConfig", Name: "missing"}, "cannot get ClusterProviderConfig"},
		{"unsupported source", &xpv1.ProviderConfigReference{Kind: "ProviderConfig", Name: "env"}, "unsupported credentials source"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ExtractCredentials(ctx, kube, tc.ref, "crossplane-system")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}
