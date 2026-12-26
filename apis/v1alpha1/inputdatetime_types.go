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

// InputDatetimeParameters are the configurable fields of an InputDatetime.
//
// +kubebuilder:validation:XValidation:rule="(has(self.hasDate) && self.hasDate) || (has(self.hasTime) && self.hasTime)",message="at least one of hasDate or hasTime must be true"
type InputDatetimeParameters struct {
	// Name is the helper name. Home Assistant generates the input_datetime_id
	// from this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// HasDate enables the date part of the helper. At least one of HasDate or
	// HasTime must be true. Home Assistant defaults to false when omitted.
	// +optional
	HasDate *bool `json:"hasDate,omitempty"`

	// HasTime enables the time part of the helper. At least one of HasDate or
	// HasTime must be true. Home Assistant defaults to false when omitted.
	// +optional
	HasTime *bool `json:"hasTime,omitempty"`

	// Icon is the helper icon, e.g. "mdi:calendar-clock".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// Initial is the optional initial value. Its format must match HasDate and
	// HasTime, following Home Assistant's input_datetime parser: date-only
	// "YYYY-MM-DD" when only HasDate is true; time-only "HH:MM:SS" when only
	// HasTime is true; date and time "YYYY-MM-DD HH:MM:SS" when both are true.
	// +optional
	Initial *string `json:"initial,omitempty"`
}

// InputDatetimeObservation are the observable fields of an InputDatetime.
type InputDatetimeObservation struct {
	// ID is the Home Assistant input_datetime_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// HasDate reports whether the helper includes a date.
	HasDate bool `json:"hasDate,omitempty"`
	// HasTime reports whether the helper includes a time.
	HasTime bool `json:"hasTime,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
	// Initial is the observed initial value, if configured.
	Initial *string `json:"initial,omitempty"`
}

// An InputDatetimeSpec defines the desired state of an InputDatetime.
type InputDatetimeSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              InputDatetimeParameters `json:"forProvider"`
}

// An InputDatetimeStatus represents the observed state of an InputDatetime.
type InputDatetimeStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          InputDatetimeObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=inputdatetimes,singular=inputdatetime,categories={crossplane,managed,homeassistant}
// An InputDatetime manages a Home Assistant input_datetime helper.
type InputDatetime struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   InputDatetimeSpec   `json:"spec"`
	Status InputDatetimeStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// InputDatetimeList contains a list of InputDatetime.
type InputDatetimeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []InputDatetime `json:"items"`
}

// InputDatetime type metadata.
var (
	InputDatetimeKind             = reflect.TypeOf(InputDatetime{}).Name()
	InputDatetimeGroupKind        = schema.GroupKind{Group: Group, Kind: InputDatetimeKind}.String()
	InputDatetimeKindAPIVersion   = InputDatetimeKind + "." + SchemeGroupVersion.String()
	InputDatetimeGroupVersionKind = SchemeGroupVersion.WithKind(InputDatetimeKind)
)
