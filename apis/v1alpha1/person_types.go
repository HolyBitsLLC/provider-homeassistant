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

// PersonParameters are the configurable fields of a Person.
type PersonParameters struct {
	// Name is the person display name. Home Assistant generates the person ID
	// from this name (slugified, suffixed on collision) when the person is
	// created.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// UserID is the Home Assistant user_id linked to this person. Omitted means
	// no linked user; set it to link a user (a user can be linked to only one
	// person). Use "" to clear the link on update.
	// +optional
	UserID *string `json:"userId,omitempty"`

	// DeviceTrackers are the device_tracker entity IDs attached to the person.
	// Omitted means an empty list.
	// +optional
	DeviceTrackers []string `json:"deviceTrackers,omitempty"`
}

// PersonObservation are the observable fields of a Person.
type PersonObservation struct {
	// ID is the Home Assistant person id (storage collection id).
	ID string `json:"id,omitempty"`
	// Name is the observed person display name.
	Name string `json:"name,omitempty"`
	// UserID is the observed linked user_id, if any.
	UserID *string `json:"userId,omitempty"`
	// DeviceTrackers are the observed attached device_tracker entity IDs.
	DeviceTrackers []string `json:"deviceTrackers,omitempty"`
}

// A PersonSpec defines the desired state of a Person.
type PersonSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              PersonParameters `json:"forProvider"`
}

// A PersonStatus represents the observed state of a Person.
type PersonStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          PersonObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=people,singular=person,categories={crossplane,managed,homeassistant}
// A Person manages an entry of the Home Assistant person storage collection via
// person/list, person/create, person/update, and person/delete.
type Person struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PersonSpec   `json:"spec"`
	Status PersonStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// PersonList contains a list of Person.
type PersonList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Person `json:"items"`
}

// Person type metadata.
var (
	PersonKind             = reflect.TypeOf(Person{}).Name()
	PersonGroupKind        = schema.GroupKind{Group: Group, Kind: PersonKind}.String()
	PersonKindAPIVersion   = PersonKind + "." + SchemeGroupVersion.String()
	PersonGroupVersionKind = SchemeGroupVersion.WithKind(PersonKind)
)
