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

// InputButtonParameters are the configurable fields of an InputButton.
type InputButtonParameters struct {
	// Name is the helper name. Home Assistant generates the input_button_id
	// from this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Icon is the helper icon, e.g. "mdi:gesture-tap-button".
	// +optional
	Icon *string `json:"icon,omitempty"`
}

// InputButtonObservation are the observable fields of an InputButton.
type InputButtonObservation struct {
	// ID is the Home Assistant input_button_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
}

// An InputButtonSpec defines the desired state of an InputButton.
type InputButtonSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              InputButtonParameters `json:"forProvider"`
}

// An InputButtonStatus represents the observed state of an InputButton.
type InputButtonStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          InputButtonObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=inputbuttons,singular=inputbutton,categories={crossplane,managed,homeassistant}
// An InputButton manages a Home Assistant input_button helper.
type InputButton struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   InputButtonSpec   `json:"spec"`
	Status InputButtonStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// InputButtonList contains a list of InputButton.
type InputButtonList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []InputButton `json:"items"`
}

// InputButton type metadata.
var (
	InputButtonKind             = reflect.TypeOf(InputButton{}).Name()
	InputButtonGroupKind        = schema.GroupKind{Group: Group, Kind: InputButtonKind}.String()
	InputButtonKindAPIVersion   = InputButtonKind + "." + SchemeGroupVersion.String()
	InputButtonGroupVersionKind = SchemeGroupVersion.WithKind(InputButtonKind)
)
