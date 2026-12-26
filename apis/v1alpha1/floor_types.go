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

// FloorParameters are the configurable fields of a Floor.
type FloorParameters struct {
	// Name is the floor name. Names are unique in Home Assistant.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Aliases are alternative names for the floor.
	// +optional
	Aliases []string `json:"aliases,omitempty"`

	// Icon is the floor icon, e.g. "mdi:home-floor-1".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// Level is the floor level number, e.g. 0 for ground floor and -1 for a
	// basement.
	// +optional
	Level *int `json:"level,omitempty"`
}

// FloorObservation are the observable fields of a Floor.
type FloorObservation struct {
	// FloorID is the Home Assistant floor_id.
	FloorID string `json:"floorId,omitempty"`
	// Name is the observed floor name.
	Name string `json:"name,omitempty"`
	// Aliases are the observed aliases.
	Aliases []string `json:"aliases,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
	// Level is the observed floor level, if any.
	Level *int `json:"level,omitempty"`
}

// A FloorSpec defines the desired state of a Floor.
type FloorSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              FloorParameters `json:"forProvider"`
}

// A FloorStatus represents the observed state of a Floor.
type FloorStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          FloorObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=floors,singular=floor,categories={crossplane,managed,homeassistant}
// A Floor manages an entry of the Home Assistant floor registry.
type Floor struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   FloorSpec   `json:"spec"`
	Status FloorStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// FloorList contains a list of Floor.
type FloorList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Floor `json:"items"`
}

// Floor type metadata.
var (
	FloorKind             = reflect.TypeOf(Floor{}).Name()
	FloorGroupKind        = schema.GroupKind{Group: Group, Kind: FloorKind}.String()
	FloorKindAPIVersion   = FloorKind + "." + SchemeGroupVersion.String()
	FloorGroupVersionKind = SchemeGroupVersion.WithKind(FloorKind)
)
