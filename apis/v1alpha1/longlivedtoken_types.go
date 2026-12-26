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

package v1alpha1

import (
	"reflect"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	xpv2 "github.com/crossplane/crossplane-runtime/v2/apis/common/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// LongLivedTokenParameters are the configurable fields of a LongLivedToken.
//
// The referenced password Secret must hold the password of a Home Assistant
// user with a username/password login. The controller logs in as that user and
// asks Home Assistant to mint a long-lived access token for it. The token value
// is written only to the connection Secret referenced by
// spec.writeConnectionSecretToRef and is never stored in status, events, or
// logs.
type LongLivedTokenParameters struct {
	// Username is the Home Assistant username of the target user.
	// +kubebuilder:validation:MinLength=1
	Username string `json:"username"`

	// PasswordSecretRef references a Secret key holding the target user's
	// password. It defaults to the managed resource's namespace when namespace
	// is omitted.
	PasswordSecretRef SecretKeySelector `json:"passwordSecretRef"`

	// ClientName is the client_name recorded on the Home Assistant refresh
	// token and used to find the token when revoking it on deletion.
	// +kubebuilder:default="Crossplane"
	// +optional
	ClientName string `json:"clientName,omitempty"`

	// LifespanDays is the token lifespan in days requested from Home
	// Assistant. Defaults to 365.
	// +kubebuilder:default=365
	// +kubebuilder:validation:Minimum=1
	// +optional
	LifespanDays int `json:"lifespanDays,omitempty"`
}

// LongLivedTokenObservation are the observable fields of a LongLivedToken.
// The token value itself is never included.
type LongLivedTokenObservation struct {
	// Username is the Home Assistant username the token belongs to.
	Username string `json:"username,omitempty"`
	// ClientName is the client_name of the issued token.
	ClientName string `json:"clientName,omitempty"`
	// LifespanDays is the lifespan in days used when the token was issued.
	LifespanDays int `json:"lifespanDays,omitempty"`
	// SecretName is the name of the connection Secret holding the token.
	SecretName string `json:"secretName,omitempty"`
	// IssuedTime is the RFC3339 time when the current token was minted.
	IssuedTime string `json:"issuedTime,omitempty"`
	// RefreshTokenID is the non-secret Home Assistant refresh token ID of the
	// current token, when it could be determined.
	RefreshTokenID string `json:"refreshTokenId,omitempty"`
	// PasswordSecretRef identifies the password Secret reference used to mint
	// the current token as <namespace>/<name>#<key>.
	PasswordSecretRef string `json:"passwordSecretRef,omitempty"`
	// PasswordSecretResourceVersion is the resourceVersion of the password
	// Secret used to mint the current token. It is used to detect rotations
	// without storing or hashing the password.
	PasswordSecretResourceVersion string `json:"passwordSecretResourceVersion,omitempty"`
}

// A LongLivedTokenSpec defines the desired state of a LongLivedToken.
type LongLivedTokenSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              LongLivedTokenParameters `json:"forProvider"`
}

// A LongLivedTokenStatus represents the observed state of a LongLivedToken.
type LongLivedTokenStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          LongLivedTokenObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:validation:XValidation:rule="has(self.spec.writeConnectionSecretToRef)",message="spec.writeConnectionSecretToRef is required for LongLivedToken"
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="USERNAME",type="string",JSONPath=".spec.forProvider.username"
// +kubebuilder:printcolumn:name="SECRET",type="string",JSONPath=".spec.writeConnectionSecretToRef.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=longlivedtokens,singular=longlivedtoken,categories={crossplane,managed,homeassistant}
// A LongLivedToken mints and revokes a Home Assistant long-lived access token
// for a password-login user and writes the token only to a connection Secret.
type LongLivedToken struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   LongLivedTokenSpec   `json:"spec"`
	Status LongLivedTokenStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LongLivedTokenList contains a list of LongLivedToken.
type LongLivedTokenList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LongLivedToken `json:"items"`
}

// LongLivedToken type metadata.
var (
	LongLivedTokenKind             = reflect.TypeOf(LongLivedToken{}).Name()
	LongLivedTokenGroupKind        = schema.GroupKind{Group: Group, Kind: LongLivedTokenKind}.String()
	LongLivedTokenKindAPIVersion   = LongLivedTokenKind + "." + SchemeGroupVersion.String()
	LongLivedTokenGroupVersionKind = SchemeGroupVersion.WithKind(LongLivedTokenKind)
)
