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
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// IntegrationSubentryParameters are the configurable fields of an
// IntegrationSubentry. Steps and sensitiveStepsSecretRef are create-time
// inputs: the controller creates subentries through Home Assistant's subentry
// flow and does not drive reconfigure or options flows.
type IntegrationSubentryParameters struct {
	// EntryID is the config entry_id that owns the subentry. Immutable.
	// +kubebuilder:validation:MinLength=1
	EntryID string `json:"entryId"`

	// SubentryType is the integration-defined subentry type. Immutable.
	// +kubebuilder:validation:MinLength=1
	SubentryType string `json:"subentryType"`

	// Steps maps a subentry flow step_id to the fields submitted for that
	// step. Use an empty object ({}) for a step whose form is submitted
	// empty. A menu step is answered with {"next_step_id": "<option>"}.
	// Steps are required when creating a new subentry unless the flow
	// completes without showing a form, and are optional when adopting an
	// existing subentry via external-name. Changing steps after creation is
	// not supported by this resource and results in an error requiring delete
	// and recreate.
	// +optional
	Steps map[string]apiextensionsv1.JSON `json:"steps,omitempty"`

	// SensitiveStepsSecretRef references a Secret whose key holds a JSON
	// object with the same step_id -> fields shape as Steps. It is read at
	// reconcile time and merged over Steps (sensitive fields win). Values are
	// never written to status, events, or logs.
	// +optional
	SensitiveStepsSecretRef *SecretKeySelector `json:"sensitiveStepsSecretRef,omitempty"`

	// Title sets a custom title on the subentry via
	// config_entries/subentries/update. When omitted the title assigned by
	// Home Assistant is observed but not managed.
	// +optional
	Title *string `json:"title,omitempty"`
}

// IntegrationSubentryObservation are the observable fields of an
// IntegrationSubentry.
type IntegrationSubentryObservation struct {
	// EntryID is the owning Home Assistant config entry_id.
	EntryID string `json:"entryId,omitempty"`
	// SubentryID is the Home Assistant subentry_id.
	SubentryID string `json:"subentryId,omitempty"`
	// SubentryType is the observed subentry type.
	SubentryType string `json:"subentryType,omitempty"`
	// Title is the current subentry title.
	Title string `json:"title,omitempty"`
	// UniqueID is the subentry unique_id, if any.
	UniqueID string `json:"uniqueId,omitempty"`
	// StepsHash is a digest of spec.forProvider.steps recorded when the
	// subentry was adopted or created. It detects create-time input changes
	// that Home Assistant cannot apply in place. Sensitive step values are not
	// part of this digest.
	StepsHash string `json:"stepsHash,omitempty"`
}

// An IntegrationSubentrySpec defines the desired state of an
// IntegrationSubentry.
type IntegrationSubentrySpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              IntegrationSubentryParameters `json:"forProvider"`
}

// An IntegrationSubentryStatus represents the observed state of an
// IntegrationSubentry.
type IntegrationSubentryStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          IntegrationSubentryObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="ENTRY-ID",type="string",JSONPath=".spec.forProvider.entryId"
// +kubebuilder:printcolumn:name="TYPE",type="string",JSONPath=".spec.forProvider.subentryType"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=integrationsubentries,singular=integrationsubentry,categories={crossplane,managed,homeassistant}
// An IntegrationSubentry manages a Home Assistant config subentry through its
// subentry flow.
type IntegrationSubentry struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   IntegrationSubentrySpec   `json:"spec"`
	Status IntegrationSubentryStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// IntegrationSubentryList contains a list of IntegrationSubentry.
type IntegrationSubentryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []IntegrationSubentry `json:"items"`
}

// IntegrationSubentry type metadata.
var (
	IntegrationSubentryKind             = reflect.TypeOf(IntegrationSubentry{}).Name()
	IntegrationSubentryGroupKind        = schema.GroupKind{Group: Group, Kind: IntegrationSubentryKind}.String()
	IntegrationSubentryKindAPIVersion   = IntegrationSubentryKind + "." + SchemeGroupVersion.String()
	IntegrationSubentryGroupVersionKind = SchemeGroupVersion.WithKind(IntegrationSubentryKind)
)
