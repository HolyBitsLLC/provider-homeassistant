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

// CounterParameters are the configurable fields of a Counter.
type CounterParameters struct {
	// Name is the helper name. Home Assistant generates the counter_id from
	// this name (slugified, with a numeric suffix on collisions).
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Icon is the helper icon, e.g. "mdi:counter".
	// +optional
	Icon *string `json:"icon,omitempty"`

	// Initial is the initial counter value. Home Assistant defaults to 0.
	// +optional
	Initial *int64 `json:"initial,omitempty"`

	// Maximum is the optional maximum value. Omitted means unbounded; an
	// explicit null is sent to Home Assistant on update to clear the bound.
	// +optional
	Maximum *int64 `json:"maximum,omitempty"`

	// Minimum is the optional minimum value. Omitted means unbounded; an
	// explicit null is sent to Home Assistant on update to clear the bound.
	// +optional
	Minimum *int64 `json:"minimum,omitempty"`

	// Restore restores the last value on Home Assistant restart. Home
	// Assistant defaults to true.
	// +optional
	Restore *bool `json:"restore,omitempty"`

	// Step is the increment/decrement step (must be positive). Home Assistant
	// defaults to 1.
	// +optional
	// +kubebuilder:validation:Minimum=1
	Step *int64 `json:"step,omitempty"`
}

// CounterObservation are the observable fields of a Counter.
type CounterObservation struct {
	// ID is the Home Assistant counter_id.
	ID string `json:"id,omitempty"`
	// Name is the observed helper name.
	Name string `json:"name,omitempty"`
	// Icon is the observed icon, if any.
	Icon *string `json:"icon,omitempty"`
	// Initial is the observed initial value.
	Initial int64 `json:"initial,omitempty"`
	// Maximum is the observed maximum value, if any.
	Maximum *int64 `json:"maximum,omitempty"`
	// Minimum is the observed minimum value, if any.
	Minimum *int64 `json:"minimum,omitempty"`
	// Restore reports whether the last value is restored on restart.
	Restore bool `json:"restore,omitempty"`
	// Step is the observed step.
	Step int64 `json:"step,omitempty"`
}

// A CounterSpec defines the desired state of a Counter.
type CounterSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              CounterParameters `json:"forProvider"`
}

// A CounterStatus represents the observed state of a Counter.
type CounterStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          CounterObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=counters,singular=counter,categories={crossplane,managed,homeassistant}
// A Counter manages a Home Assistant counter helper.
type Counter struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CounterSpec   `json:"spec"`
	Status CounterStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CounterList contains a list of Counter.
type CounterList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Counter `json:"items"`
}

// Counter type metadata.
var (
	CounterKind             = reflect.TypeOf(Counter{}).Name()
	CounterGroupKind        = schema.GroupKind{Group: Group, Kind: CounterKind}.String()
	CounterKindAPIVersion   = CounterKind + "." + SchemeGroupVersion.String()
	CounterGroupVersionKind = SchemeGroupVersion.WithKind(CounterKind)
)
