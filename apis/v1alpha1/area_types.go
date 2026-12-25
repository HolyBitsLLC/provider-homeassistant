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

// AreaParameters are the configurable fields of an Area.
type AreaParameters struct {
	// Name is the area name.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Aliases are alternative names for the area.
	// +optional
	Aliases []string `json:"aliases,omitempty"`

	// FloorID is the floor the area belongs to.
	// +optional
	FloorID *string `json:"floorId,omitempty"`

	// Icon is the area icon, e.g. "mdi:sofa".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// Labels are label IDs assigned to the area.
	// +optional
	Labels []string `json:"labels,omitempty"`

	// Picture is a picture URL or path for the area.
	// +optional
	Picture *string `json:"picture,omitempty"`

	// TemperatureEntityID is the entity used for the area temperature.
	// +optional
	TemperatureEntityID *string `json:"temperatureEntityId,omitempty"`

	// HumidityEntityID is the entity used for the area humidity.
	// +optional
	HumidityEntityID *string `json:"humidityEntityId,omitempty"`
}

// AreaObservation are the observable fields of an Area.
type AreaObservation struct {
	// AreaID is the Home Assistant area_id.
	AreaID string `json:"areaId,omitempty"`
	// Name is the observed area name.
	Name string `json:"name,omitempty"`
	// Aliases are the observed aliases.
	Aliases []string `json:"aliases,omitempty"`
	// FloorID is the observed floor ID.
	FloorID *string `json:"floorId,omitempty"`
	// Icon is the observed icon.
	Icon *string `json:"icon,omitempty"`
	// Labels are the observed label IDs.
	Labels []string `json:"labels,omitempty"`
	// Picture is the observed picture.
	Picture *string `json:"picture,omitempty"`
	// TemperatureEntityID is the observed temperature entity ID.
	TemperatureEntityID *string `json:"temperatureEntityId,omitempty"`
	// HumidityEntityID is the observed humidity entity ID.
	HumidityEntityID *string `json:"humidityEntityId,omitempty"`
}

// An AreaSpec defines the desired state of an Area.
type AreaSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              AreaParameters `json:"forProvider"`
}

// An AreaStatus represents the observed state of an Area.
type AreaStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          AreaObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=areas,singular=area,categories={crossplane,managed,homeassistant}
// An Area manages an entry of the Home Assistant area registry.
type Area struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AreaSpec   `json:"spec"`
	Status AreaStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AreaList contains a list of Area.
type AreaList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Area `json:"items"`
}

// Area type metadata.
var (
	AreaKind             = reflect.TypeOf(Area{}).Name()
	AreaGroupKind        = schema.GroupKind{Group: Group, Kind: AreaKind}.String()
	AreaKindAPIVersion   = AreaKind + "." + SchemeGroupVersion.String()
	AreaGroupVersionKind = SchemeGroupVersion.WithKind(AreaKind)
)
