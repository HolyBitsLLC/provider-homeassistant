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

// TimerParameters are the configurable fields of a Timer.
type TimerParameters struct {
	// Name is the helper name. Home Assistant generates the timer_id from this
	// name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Icon is the helper icon, e.g. "mdi:timer-outline".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// Duration is the default timer duration in Home Assistant time period
	// syntax: "HH:MM", "HH:MM:SS", or "HH:MM:SS.F", e.g. "00:05:00".
	// Home Assistant normalizes stored values to "H:MM:SS"; the controller
	// compares durations by value. Home Assistant defaults to "0:00:00".
	// +optional
	Duration *string `json:"duration,omitempty"`

	// Restore restores the timer state on Home Assistant restart. Home
	// Assistant defaults to false.
	// +optional
	Restore *bool `json:"restore,omitempty"`
}

// TimerObservation are the observable fields of a Timer.
type TimerObservation struct {
	// ID is the Home Assistant timer_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
	// Duration is the observed default duration as stored by Home Assistant.
	Duration string `json:"duration,omitempty"`
	// Restore reports whether state is restored on restart.
	Restore bool `json:"restore,omitempty"`
}

// A TimerSpec defines the desired state of a Timer.
type TimerSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              TimerParameters `json:"forProvider"`
}

// A TimerStatus represents the observed state of a Timer.
type TimerStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          TimerObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=timers,singular=timer,categories={crossplane,managed,homeassistant}
// A Timer manages a Home Assistant timer helper.
type Timer struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TimerSpec   `json:"spec"`
	Status TimerStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TimerList contains a list of Timer.
type TimerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Timer `json:"items"`
}

// Timer type metadata.
var (
	TimerKind             = reflect.TypeOf(Timer{}).Name()
	TimerGroupKind        = schema.GroupKind{Group: Group, Kind: TimerKind}.String()
	TimerKindAPIVersion   = TimerKind + "." + SchemeGroupVersion.String()
	TimerGroupVersionKind = SchemeGroupVersion.WithKind(TimerKind)
)
