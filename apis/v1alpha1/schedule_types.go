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

// ScheduleTimeRange is one time range in a weekly schedule day. Home
// Assistant stores times as 24-hour "HH:MM:SS" strings ("HH:MM" and "H:MM:SS"
// from the spec are normalized by comparison); "24:00:00" is valid for To as
// the end of day. Ranges in a day must not overlap and are ordered by From.
type ScheduleTimeRange struct {
	// From is the inclusive start time of the range, e.g. "08:00:00".
	// +kubebuilder:validation:MinLength=1
	From string `json:"from"`

	// To is the exclusive end time of the range, e.g. "12:30:00" or
	// "24:00:00" for the end of the day.
	// +kubebuilder:validation:MinLength=1
	To string `json:"to"`

	// Data is optional custom metadata attached to the range (for example
	// {"state": "comfort"}). Home Assistant accepts string, boolean, integer,
	// and float values.
	// +optional
	Data map[string]apiextensionsv1.JSON `json:"data,omitempty"`
}

// ScheduleParameters are the configurable fields of a Schedule.
type ScheduleParameters struct {
	// Name is the helper name. Home Assistant generates the schedule_id from
	// this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Icon is the helper icon, e.g. "mdi:calendar-clock".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// Monday is the list of time ranges for Monday.
	// +optional
	Monday []ScheduleTimeRange `json:"monday,omitempty"`

	// Tuesday is the list of time ranges for Tuesday.
	// +optional
	Tuesday []ScheduleTimeRange `json:"tuesday,omitempty"`

	// Wednesday is the list of time ranges for Wednesday.
	// +optional
	Wednesday []ScheduleTimeRange `json:"wednesday,omitempty"`

	// Thursday is the list of time ranges for Thursday.
	// +optional
	Thursday []ScheduleTimeRange `json:"thursday,omitempty"`

	// Friday is the list of time ranges for Friday.
	// +optional
	Friday []ScheduleTimeRange `json:"friday,omitempty"`

	// Saturday is the list of time ranges for Saturday.
	// +optional
	Saturday []ScheduleTimeRange `json:"saturday,omitempty"`

	// Sunday is the list of time ranges for Sunday.
	// +optional
	Sunday []ScheduleTimeRange `json:"sunday,omitempty"`
}

// ScheduleObservation are the observable fields of a Schedule.
type ScheduleObservation struct {
	// ID is the Home Assistant schedule_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
	// Monday is the observed list of time ranges for Monday.
	Monday []ScheduleTimeRange `json:"monday,omitempty"`
	// Tuesday is the observed list of time ranges for Tuesday.
	Tuesday []ScheduleTimeRange `json:"tuesday,omitempty"`
	// Wednesday is the observed list of time ranges for Wednesday.
	Wednesday []ScheduleTimeRange `json:"wednesday,omitempty"`
	// Thursday is the observed list of time ranges for Thursday.
	Thursday []ScheduleTimeRange `json:"thursday,omitempty"`
	// Friday is the observed list of time ranges for Friday.
	Friday []ScheduleTimeRange `json:"friday,omitempty"`
	// Saturday is the observed list of time ranges for Saturday.
	Saturday []ScheduleTimeRange `json:"saturday,omitempty"`
	// Sunday is the observed list of time ranges for Sunday.
	Sunday []ScheduleTimeRange `json:"sunday,omitempty"`
}

// A ScheduleSpec defines the desired state of a Schedule.
type ScheduleSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              ScheduleParameters `json:"forProvider"`
}

// A ScheduleStatus represents the observed state of a Schedule.
type ScheduleStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          ScheduleObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=schedules,singular=schedule,categories={crossplane,managed,homeassistant}
// A Schedule manages a Home Assistant schedule helper.
type Schedule struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ScheduleSpec   `json:"spec"`
	Status ScheduleStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ScheduleList contains a list of Schedule.
type ScheduleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Schedule `json:"items"`
}

// Schedule type metadata.
var (
	ScheduleKind             = reflect.TypeOf(Schedule{}).Name()
	ScheduleGroupKind        = schema.GroupKind{Group: Group, Kind: ScheduleKind}.String()
	ScheduleKindAPIVersion   = ScheduleKind + "." + SchemeGroupVersion.String()
	ScheduleGroupVersionKind = SchemeGroupVersion.WithKind(ScheduleKind)
)
