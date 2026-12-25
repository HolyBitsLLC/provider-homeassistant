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

// UserParameters are the configurable fields of a User.
//
// +kubebuilder:validation:XValidation:rule="!has(self.username) || size(self.username) > 0",message="username must not be empty"
// +kubebuilder:validation:XValidation:rule="!has(self.passwordSecretRef) || has(self.username)",message="username is required when passwordSecretRef is set"
type UserParameters struct {
	// Name is the display name of the Home Assistant user.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Username is the password-login username for the Home Assistant auth
	// provider. Requires passwordSecretRef when the user has no such login yet.
	// +optional
	Username *string `json:"username,omitempty"`

	// PasswordSecretRef references a Secret key holding the password for the
	// Home Assistant auth provider. The value is never written to status,
	// events, or logs. Literal passwords are intentionally not supported.
	// +optional
	PasswordSecretRef *SecretKeySelector `json:"passwordSecretRef,omitempty"`

	// Group is the Home Assistant role mapped to system-admin, system-users, or
	// system-read-only. Defaults to "user".
	// +kubebuilder:validation:Enum=admin;user;read-only
	// +kubebuilder:default="user"
	// +optional
	Group string `json:"group,omitempty"`

	// LocalOnly restricts the user to local network authentication.
	// +optional
	LocalOnly *bool `json:"localOnly,omitempty"`

	// IsActive controls whether the user can log in. Defaults to true.
	// +kubebuilder:default=true
	// +optional
	IsActive *bool `json:"isActive,omitempty"`
}

// UserObservation are the observable fields of a User.
type UserObservation struct {
	// UserID is the Home Assistant user ID.
	UserID string `json:"userId,omitempty"`
	// Username is the observed Home Assistant password-login username.
	Username string `json:"username,omitempty"`
	// Group is the observed group mapped to admin, user, or read-only.
	Group string `json:"group,omitempty"`
	// IsAdmin reports whether the user is in system-admin.
	IsAdmin bool `json:"isAdmin,omitempty"`
	// IsOwner reports whether the user is the Home Assistant owner.
	IsOwner bool `json:"isOwner,omitempty"`
	// IsActive reports whether the user is active.
	IsActive bool `json:"isActive,omitempty"`
	// LocalOnly reports whether the user is restricted to local access.
	LocalOnly bool `json:"localOnly,omitempty"`
	// HasCredentials reports whether the user has any credentials.
	HasCredentials bool `json:"hasCredentials,omitempty"`
	// HasPasswordLogin reports whether the user has a Home Assistant
	// username/password credential.
	HasPasswordLogin bool `json:"hasPasswordLogin,omitempty"`
	// PasswordSecretResourceVersion is the resourceVersion of the Secret that
	// was last applied as the user's password. It is used to detect password
	// rotations without storing or hashing the password in status.
	PasswordSecretResourceVersion string `json:"passwordSecretResourceVersion,omitempty"`
}

// A UserSpec defines the desired state of a User.
type UserSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              UserParameters `json:"forProvider"`
}

// A UserStatus represents the observed state of a User.
type UserStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          UserObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="GROUP",type="string",JSONPath=".spec.forProvider.group"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,homeassistant}
// A User manages a Home Assistant user and optional password login.
type User struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   UserSpec   `json:"spec"`
	Status UserStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// UserList contains a list of User.
type UserList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []User `json:"items"`
}

// User type metadata.
var (
	UserKind             = reflect.TypeOf(User{}).Name()
	UserGroupKind        = schema.GroupKind{Group: Group, Kind: UserKind}.String()
	UserKindAPIVersion   = UserKind + "." + SchemeGroupVersion.String()
	UserGroupVersionKind = SchemeGroupVersion.WithKind(UserKind)
)
