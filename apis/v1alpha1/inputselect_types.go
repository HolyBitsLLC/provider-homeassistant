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

// InputSelectParameters are the configurable fields of an InputSelect.
type InputSelectParameters struct {
	// Name is the helper name. Home Assistant generates the input_select_id
	// from this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Options is the non-empty list of unique selectable options.
	// +kubebuilder:validation:MinItems=1
	Options []string `json:"options"`

	// Initial is the optional initial option. When set it must be one of
	// Options.
	// +optional
	Initial *string `json:"initial,omitempty"`

	// Icon is the helper icon, e.g. "mdi:format-list-bulleted".
	// +optional
	Icon *string `json:"icon,omitempty"`
}

// InputSelectObservation are the observable fields of an InputSelect.
type InputSelectObservation struct {
	// ID is the Home Assistant input_select_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Options are the observed options in order.
	Options []string `json:"options,omitempty"`
	// Initial is the observed initial option, if configured.
	Initial *string `json:"initial,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
}

// An InputSelectSpec defines the desired state of an InputSelect.
type InputSelectSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              InputSelectParameters `json:"forProvider"`
}

// An InputSelectStatus represents the observed state of an InputSelect.
type InputSelectStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          InputSelectObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=inputselects,singular=inputselect,categories={crossplane,managed,homeassistant}
// An InputSelect manages a Home Assistant input_select helper.
type InputSelect struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   InputSelectSpec   `json:"spec"`
	Status InputSelectStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// InputSelectList contains a list of InputSelect.
type InputSelectList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []InputSelect `json:"items"`
}

// InputSelect type metadata.
var (
	InputSelectKind             = reflect.TypeOf(InputSelect{}).Name()
	InputSelectGroupKind        = schema.GroupKind{Group: Group, Kind: InputSelectKind}.String()
	InputSelectKindAPIVersion   = InputSelectKind + "." + SchemeGroupVersion.String()
	InputSelectGroupVersionKind = SchemeGroupVersion.WithKind(InputSelectKind)
)
