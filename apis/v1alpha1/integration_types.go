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

// IntegrationParameters are the configurable fields of an Integration.
//
// Steps and sensitiveStepsSecretRef are create-time inputs: Home Assistant
// does not expose config entry inputs and cannot update them in place.
//
// +kubebuilder:validation:XValidation:rule="size(self.domain) > 0",message="domain must not be empty"
type IntegrationParameters struct {
	// Domain is the Home Assistant integration domain (config flow handler),
	// for example "shelly" or "esphome".
	// +kubebuilder:validation:MinLength=1
	Domain string `json:"domain"`

	// Steps maps a config flow step_id to the fields submitted for that step.
	// Use an empty object ({}) for a step whose form is submitted empty. A menu
	// step is answered with {"next_step_id": "<option>"}.
	//
	// Steps are required when creating a new entry unless the flow completes
	// without showing a form. They are optional when adopting an existing entry
	// via the crossplane.io/external-name annotation. Changing steps after
	// creation is not supported by Home Assistant and results in an error
	// requiring delete and recreate.
	// +optional
	Steps map[string]apiextensionsv1.JSON `json:"steps,omitempty"`

	// SensitiveStepsSecretRef references a Secret whose key holds a JSON object
	// with the same step_id -> fields shape as Steps. It is read at reconcile
	// time and merged over Steps (sensitive fields win). Values are never
	// written to status, events, or logs.
	// +optional
	SensitiveStepsSecretRef *SecretKeySelector `json:"sensitiveStepsSecretRef,omitempty"`

	// Disabled controls whether the config entry is disabled (disabled_by is
	// "user") or enabled. When omitted the disabled state is observed but not
	// managed.
	// +optional
	Disabled *bool `json:"disabled,omitempty"`

	// TitleOverride sets a custom title on the config entry. When omitted the
	// title assigned by Home Assistant is observed but not managed.
	// +optional
	TitleOverride *string `json:"titleOverride,omitempty"`
}

// IntegrationObservation are the observable fields of an Integration.
type IntegrationObservation struct {
	// EntryID is the Home Assistant config entry_id.
	EntryID string `json:"entryId,omitempty"`
	// Domain is the config entry domain.
	Domain string `json:"domain,omitempty"`
	// Title is the current config entry title.
	Title string `json:"title,omitempty"`
	// State is the config entry state (for example "loaded").
	State string `json:"state,omitempty"`
	// Source is the config entry source (for example "user").
	Source string `json:"source,omitempty"`
	// DisabledBy is the value of disabled_by, empty when the entry is enabled.
	DisabledBy string `json:"disabledBy,omitempty"`
	// Reason is the config entry reason, if any.
	Reason string `json:"reason,omitempty"`
	// ErrorReason is the config entry error reason, if any.
	ErrorReason string `json:"errorReason,omitempty"`
	// StepsHash is a digest of spec.forProvider.steps recorded when the entry
	// was adopted or created. It is used to detect create-time input changes
	// that Home Assistant cannot apply in place. Sensitive step values are not
	// part of this digest.
	StepsHash string `json:"stepsHash,omitempty"`
}

// An IntegrationSpec defines the desired state of an Integration.
type IntegrationSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              IntegrationParameters `json:"forProvider"`
}

// An IntegrationStatus represents the observed state of an Integration.
type IntegrationStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          IntegrationObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="DOMAIN",type="string",JSONPath=".spec.forProvider.domain"
// +kubebuilder:printcolumn:name="TITLE",type="string",JSONPath=".status.atProvider.title"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,homeassistant}
// An Integration manages a Home Assistant config entry through its config flow.
type Integration struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   IntegrationSpec   `json:"spec"`
	Status IntegrationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// IntegrationList contains a list of Integration.
type IntegrationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Integration `json:"items"`
}

// Integration type metadata.
var (
	IntegrationKind             = reflect.TypeOf(Integration{}).Name()
	IntegrationGroupKind        = schema.GroupKind{Group: Group, Kind: IntegrationKind}.String()
	IntegrationKindAPIVersion   = IntegrationKind + "." + SchemeGroupVersion.String()
	IntegrationGroupVersionKind = SchemeGroupVersion.WithKind(IntegrationKind)
)
