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

// InputNumberParameters are the configurable fields of an InputNumber.
//
// +kubebuilder:validation:XValidation:rule="self.min < self.max",message="min must be less than max"
type InputNumberParameters struct {
	// Name is the helper name. Home Assistant generates the input_number_id
	// from this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Min is the minimum value (inclusive).
	Min float64 `json:"min"`

	// Max is the maximum value (inclusive) and must be greater than Min.
	Max float64 `json:"max"`

	// Initial is the optional initial value. It must be between Min and Max.
	// Home Assistant drops this field from persisted storage when it loads, so
	// it may be re-applied once after a Home Assistant restart.
	// +optional
	Initial *float64 `json:"initial,omitempty"`

	// Step is the step size for the value. Home Assistant defaults to 1.
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:ExclusiveMinimum=true
	Step *float64 `json:"step,omitempty"`

	// Icon is the helper icon, e.g. "mdi:thermometer".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// UnitOfMeasurement is the unit shown next to the value, e.g. "°C".
	// +optional
	UnitOfMeasurement *string `json:"unitOfMeasurement,omitempty"`

	// DeviceClass is the Home Assistant number device class, e.g.
	// "temperature". Home Assistant validates the unit against the class.
	// +optional
	DeviceClass *string `json:"deviceClass,omitempty"`

	// Mode is the frontend control style: "slider" (default) or "box".
	// +optional
	// +kubebuilder:validation:Enum=box;slider
	Mode *string `json:"mode,omitempty"`
}

// InputNumberObservation are the observable fields of an InputNumber.
type InputNumberObservation struct {
	// ID is the Home Assistant input_number_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Min is the observed minimum value.
	Min float64 `json:"min,omitempty"`
	// Max is the observed maximum value.
	Max float64 `json:"max,omitempty"`
	// Initial is the observed initial value, if any.
	Initial *float64 `json:"initial,omitempty"`
	// Step is the observed step size.
	Step float64 `json:"step,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
	// UnitOfMeasurement is the observed unit of measurement, if any.
	UnitOfMeasurement *string `json:"unitOfMeasurement,omitempty"`
	// DeviceClass is the observed device class, if any.
	DeviceClass *string `json:"deviceClass,omitempty"`
	// Mode is the observed frontend mode.
	Mode string `json:"mode,omitempty"`
}

// An InputNumberSpec defines the desired state of an InputNumber.
type InputNumberSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              InputNumberParameters `json:"forProvider"`
}

// An InputNumberStatus represents the observed state of an InputNumber.
type InputNumberStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          InputNumberObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=inputnumbers,singular=inputnumber,categories={crossplane,managed,homeassistant}
// An InputNumber manages a Home Assistant input_number helper.
type InputNumber struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   InputNumberSpec   `json:"spec"`
	Status InputNumberStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// InputNumberList contains a list of InputNumber.
type InputNumberList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []InputNumber `json:"items"`
}

// InputNumber type metadata.
var (
	InputNumberKind             = reflect.TypeOf(InputNumber{}).Name()
	InputNumberGroupKind        = schema.GroupKind{Group: Group, Kind: InputNumberKind}.String()
	InputNumberKindAPIVersion   = InputNumberKind + "." + SchemeGroupVersion.String()
	InputNumberGroupVersionKind = SchemeGroupVersion.WithKind(InputNumberKind)
)
