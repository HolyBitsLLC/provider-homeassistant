/*
Copyright 2025 The HolyBitsLLC Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package providerconfig resolves ProviderConfig credentials and Secrets used
// by managed resources.
package providerconfig

import (
	"context"
	"fmt"
	"strings"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

const (
	errGetPC     = "cannot get ProviderConfig"
	errGetCPC    = "cannot get ClusterProviderConfig"
	errGetCreds  = "cannot get credentials"
	errGetSecret = "cannot get credentials Secret"
)

// ExtractCredentials resolves the ProviderConfigRef of a managed resource and
// returns the raw credentials JSON. Namespaced ProviderConfigs are read from
// the managed resource's namespace; ClusterProviderConfigs are cluster-scoped.
// Supported sources are Secret and Filesystem.
func ExtractCredentials(ctx context.Context, kube client.Client, ref *xpv1.ProviderConfigReference, namespace string) ([]byte, error) {
	if ref == nil {
		return nil, fmt.Errorf("providerConfigRef is required")
	}

	var (
		cd              v1alpha1.ProviderCredentials
		defaultSecretNS string
	)

	switch ref.Kind {
	case "ProviderConfig":
		if ref.Name == "" {
			return nil, fmt.Errorf("%s: name is required", errGetPC)
		}
		pc := &v1alpha1.ProviderConfig{}
		if err := kube.Get(ctx, types.NamespacedName{Name: ref.Name, Namespace: namespace}, pc); err != nil {
			return nil, fmt.Errorf("%s %s/%s: %w", errGetPC, namespace, ref.Name, err)
		}
		cd = pc.Spec.Credentials
		defaultSecretNS = namespace
	case "", "ClusterProviderConfig":
		if ref.Name == "" {
			return nil, fmt.Errorf("%s: name is required", errGetCPC)
		}
		cpc := &v1alpha1.ClusterProviderConfig{}
		if err := kube.Get(ctx, types.NamespacedName{Name: ref.Name}, cpc); err != nil {
			return nil, fmt.Errorf("%s %s: %w", errGetCPC, ref.Name, err)
		}
		cd = cpc.Spec.Credentials
	default:
		return nil, fmt.Errorf("unsupported provider config kind %q", ref.Kind)
	}

	switch cd.Source {
	case xpv1.CredentialsSourceSecret:
		if cd.SecretRef == nil {
			return nil, fmt.Errorf("credentials.secretRef is required when credentials.source is Secret")
		}
		ns := cd.SecretRef.Namespace
		if ns == "" {
			ns = defaultSecretNS
		}
		if ns == "" {
			return nil, fmt.Errorf("credentials.secretRef.namespace is required for a ClusterProviderConfig")
		}
		if cd.SecretRef.Name == "" || cd.SecretRef.Key == "" {
			return nil, fmt.Errorf("credentials.secretRef.name and credentials.secretRef.key are required")
		}
		secret := &corev1.Secret{}
		if err := kube.Get(ctx, types.NamespacedName{Name: cd.SecretRef.Name, Namespace: ns}, secret); err != nil {
			return nil, fmt.Errorf("%s %s/%s: %w", errGetSecret, ns, cd.SecretRef.Name, err)
		}
		data, ok := secret.Data[cd.SecretRef.Key]
		if !ok {
			return nil, fmt.Errorf("credentials Secret %s/%s has no key %q", ns, cd.SecretRef.Name, cd.SecretRef.Key)
		}
		return append([]byte(nil), data...), nil

	case xpv1.CredentialsSourceFilesystem:
		if cd.Fs == nil || strings.TrimSpace(cd.Fs.Path) == "" {
			return nil, fmt.Errorf("credentials.fs is required when credentials.source is Filesystem")
		}
		data, err := resource.CommonCredentialExtractor(ctx, cd.Source, kube, cd.CommonCredentialSelectors)
		if err != nil {
			return nil, fmt.Errorf("%s from filesystem: %w", errGetCreds, err)
		}
		return data, nil

	default:
		return nil, fmt.Errorf("unsupported credentials source %q; supported sources are Secret and Filesystem", cd.Source)
	}
}

// NewClient resolves credentials for ref and constructs a Home Assistant
// client. Credential contents and tokens are never included in returned errors.
func NewClient(ctx context.Context, kube client.Client, ref *xpv1.ProviderConfigReference, namespace string) (*ha.Client, error) {
	data, err := ExtractCredentials(ctx, kube, ref, namespace)
	if err != nil {
		return nil, err
	}
	cfg, err := ha.ParseCredentials(data)
	if err != nil {
		return nil, err
	}
	return ha.NewClient(cfg)
}

// SecretResourceVersion returns the resourceVersion of the referenced Secret
// without reading or returning its contents. Errors never include Secret data.
func SecretResourceVersion(ctx context.Context, kube client.Client, defaultNamespace string, ref *v1alpha1.SecretKeySelector) (string, error) {
	if ref == nil {
		return "", fmt.Errorf("secret reference is required")
	}
	ns := ref.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	if ns == "" {
		return "", fmt.Errorf("secret %q: namespace is required", ref.Name)
	}
	if ref.Name == "" || ref.Key == "" {
		return "", fmt.Errorf("secret reference requires name and key")
	}
	secret := &corev1.Secret{}
	if err := kube.Get(ctx, types.NamespacedName{Name: ref.Name, Namespace: ns}, secret); err != nil {
		return "", fmt.Errorf("cannot get Secret %s/%s: %w", ns, ref.Name, err)
	}
	if _, ok := secret.Data[ref.Key]; !ok {
		return "", fmt.Errorf("Secret %s/%s has no key %q", ns, ref.Name, ref.Key)
	}
	return secret.ResourceVersion, nil
}

// ReadSecretKey reads a key from a Kubernetes Secret. When ref.Namespace is
// empty, defaultNamespace is used. It returns the value, the Secret's
// resourceVersion, and an error. Errors never include the value.
func ReadSecretKey(ctx context.Context, kube client.Client, defaultNamespace string, ref *v1alpha1.SecretKeySelector) ([]byte, string, error) {
	if ref == nil {
		return nil, "", fmt.Errorf("secret reference is required")
	}
	ns := ref.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	if ns == "" {
		return nil, "", fmt.Errorf("secret %q: namespace is required", ref.Name)
	}
	if ref.Name == "" || ref.Key == "" {
		return nil, "", fmt.Errorf("secret reference requires name and key")
	}
	secret := &corev1.Secret{}
	if err := kube.Get(ctx, types.NamespacedName{Name: ref.Name, Namespace: ns}, secret); err != nil {
		return nil, "", fmt.Errorf("cannot get Secret %s/%s: %w", ns, ref.Name, err)
	}
	value, ok := secret.Data[ref.Key]
	if !ok {
		return nil, "", fmt.Errorf("Secret %s/%s has no key %q", ns, ref.Name, ref.Key)
	}
	return append([]byte(nil), value...), secret.ResourceVersion, nil
}
