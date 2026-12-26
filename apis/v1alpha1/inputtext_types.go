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

// InputTextParameters are the configurable fields of an InputText.
//
// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.max) || self.min <= self.max",message="min must be less than or equal to max"
type InputTextParameters struct {
	// Name is the helper name. Home Assistant generates the input_text_id
	// from this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Min is the minimum text length (0-255). Home Assistant defaults to 0.
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=255
	Min *int `json:"min,omitempty"`

	// Max is the maximum text length (1-255). Home Assistant defaults to 100.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=255
	Max *int64 `json:"max,omitempty"`

	// Initial is the optional initial text value (default ""). It is treated
	// as a potentially sensitive value: it is never written to status,
	// events, logs, or error messages. It must satisfy Min/Max on create.
	// +optional
	Initial *string `json:"initial,omitempty"`

	// Icon is the helper icon, e.g. "mdi:form-textbox".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// UnitOfMeasurement is an optional unit shown next to the value.
	// +optional
	UnitOfMeasurement *string `json:"unitOfMeasurement,omitempty"`

	// Pattern is an optional Home Assistant validation pattern for the value.
	// +optional
	Pattern *string `json:"pattern,omitempty"`

	// Mode is the frontend input style: "text" (default) or "password".
	// +optional
	// +kubebuilder:validation:Enum=text;password
	Mode *string `json:"mode,omitempty"`
}

// InputTextObservation are the observable fields of an InputText. Initial is
// intentionally omitted because it may contain a password or other secret.
type InputTextObservation struct {
	// ID is the Home Assistant input_text_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Min is the observed minimum text length.
	Min int `json:"min,omitempty"`
	// Max is the observed maximum text length.
	Max int64 `json:"max,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
	// UnitOfMeasurement is the observed unit of measurement, if any.
	UnitOfMeasurement *string `json:"unitOfMeasurement,omitempty"`
	// Pattern is the observed validation pattern, if any.
	Pattern *string `json:"pattern,omitempty"`
	// Mode is the observed frontend input mode.
	Mode string `json:"mode,omitempty"`
}

// An InputTextSpec defines the desired state of an InputText.
type InputTextSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              InputTextParameters `json:"forProvider"`
}

// An InputTextStatus represents the observed state of an InputText.
type InputTextStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          InputTextObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=inputtexts,singular=inputtext,categories={crossplane,managed,homeassistant}
// An InputText manages a Home Assistant input_text helper.
type InputText struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   InputTextSpec   `json:"spec"`
	Status InputTextStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// InputTextList contains a list of InputText.
type InputTextList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []InputText `json:"items"`
}

// InputText type metadata.
var (
	InputTextKind             = reflect.TypeOf(InputText{}).Name()
	InputTextGroupKind        = schema.GroupKind{Group: Group, Kind: InputTextKind}.String()
	InputTextKindAPIVersion   = InputTextKind + "." + SchemeGroupVersion.String()
	InputTextGroupVersionKind = SchemeGroupVersion.WithKind(InputTextKind)
)
