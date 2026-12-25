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

// IntegrationOptionsParameters are the configurable fields of an
// IntegrationOptions resource.
//
// +kubebuilder:validation:XValidation:rule="has(self.entryId) != has(self.entryRef)",message="exactly one of entryId or entryRef must be specified"
// +kubebuilder:validation:XValidation:rule="!has(self.entryId) || size(self.entryId) > 0",message="entryId must not be empty"
type IntegrationOptionsParameters struct {
	// EntryID is the Home Assistant config entry_id whose options this
	// resource manages. Mutually exclusive with EntryRef.
	// +optional
	EntryID string `json:"entryId,omitempty"`

	// EntryRef references an Integration resource in the same namespace.
	// Mutually exclusive with EntryID.
	// +optional
	EntryRef *LocalReference `json:"entryRef,omitempty"`

	// Steps maps an options flow step_id to the fields to set. Only fields
	// provided here (or in SensitiveStepsSecretRef) are managed. When omitted
	// the options flow is not modified.
	// +optional
	Steps map[string]apiextensionsv1.JSON `json:"steps,omitempty"`

	// SensitiveStepsSecretRef references a Secret whose key holds a JSON object
	// with the same step_id -> fields shape as Steps. It is read at reconcile
	// time and merged over Steps (sensitive fields win). Values are never
	// written to status, events, or logs.
	// +optional
	SensitiveStepsSecretRef *SecretKeySelector `json:"sensitiveStepsSecretRef,omitempty"`
}

// IntegrationOptionsObservation are the observable fields of an
// IntegrationOptions resource.
type IntegrationOptionsObservation struct {
	// EntryID is the Home Assistant config entry_id.
	EntryID string `json:"entryId,omitempty"`
	// StepID is the first step_id shown by the options flow when last observed.
	StepID string `json:"stepId,omitempty"`
	// StepsHash is a digest of the desired steps state (including the
	// referenced Secret's resourceVersion, never its contents) that was last
	// applied. It lets the controller detect desired changes to steps that
	// cannot be read back from the first form.
	StepsHash string `json:"stepsHash,omitempty"`
}

// An IntegrationOptionsSpec defines the desired state of an
// IntegrationOptions resource.
type IntegrationOptionsSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              IntegrationOptionsParameters `json:"forProvider"`
}

// An IntegrationOptionsStatus represents the observed state of an
// IntegrationOptions resource.
type IntegrationOptionsStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          IntegrationOptionsObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="ENTRY-ID",type="string",JSONPath=".status.atProvider.entryId"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,homeassistant}
// An IntegrationOptions manages the options flow of an existing Home Assistant
// config entry.
type IntegrationOptions struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   IntegrationOptionsSpec   `json:"spec"`
	Status IntegrationOptionsStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// IntegrationOptionsList contains a list of IntegrationOptions.
type IntegrationOptionsList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []IntegrationOptions `json:"items"`
}

// IntegrationOptions type metadata.
var (
	IntegrationOptionsKind             = reflect.TypeOf(IntegrationOptions{}).Name()
	IntegrationOptionsGroupKind        = schema.GroupKind{Group: Group, Kind: IntegrationOptionsKind}.String()
	IntegrationOptionsKindAPIVersion   = IntegrationOptionsKind + "." + SchemeGroupVersion.String()
	IntegrationOptionsGroupVersionKind = SchemeGroupVersion.WithKind(IntegrationOptionsKind)
)
