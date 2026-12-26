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

// InputBooleanParameters are the configurable fields of an InputBoolean.
type InputBooleanParameters struct {
	// Name is the helper name. Home Assistant generates the input_boolean_id
	// from this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Initial is the initial state of the helper on Home Assistant startup.
	// Home Assistant defaults to false when omitted.
	// +optional
	Initial *bool `json:"initial,omitempty"`

	// Icon is the helper icon, e.g. "mdi:toggle-switch".
	// +optional
	Icon *string `json:"icon,omitempty"`
}

// InputBooleanObservation are the observable fields of an InputBoolean.
type InputBooleanObservation struct {
	// ID is the Home Assistant input_boolean_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Initial is the observed initial state, if configured.
	Initial *bool `json:"initial,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
}

// An InputBooleanSpec defines the desired state of an InputBoolean.
type InputBooleanSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              InputBooleanParameters `json:"forProvider"`
}

// An InputBooleanStatus represents the observed state of an InputBoolean.
type InputBooleanStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          InputBooleanObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=inputbooleans,singular=inputboolean,categories={crossplane,managed,homeassistant}
// An InputBoolean manages a Home Assistant input_boolean helper.
type InputBoolean struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   InputBooleanSpec   `json:"spec"`
	Status InputBooleanStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// InputBooleanList contains a list of InputBoolean.
type InputBooleanList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []InputBoolean `json:"items"`
}

// InputBoolean type metadata.
var (
	InputBooleanKind             = reflect.TypeOf(InputBoolean{}).Name()
	InputBooleanGroupKind        = schema.GroupKind{Group: Group, Kind: InputBooleanKind}.String()
	InputBooleanKindAPIVersion   = InputBooleanKind + "." + SchemeGroupVersion.String()
	InputBooleanGroupVersionKind = SchemeGroupVersion.WithKind(InputBooleanKind)
)
