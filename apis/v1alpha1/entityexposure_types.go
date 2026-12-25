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

// EntityExposureParameters are the configurable fields of an EntityExposure.
type EntityExposureParameters struct {
	// EntityID is the Home Assistant entity_id, e.g. "light.kitchen".
	// +kubebuilder:validation:MinLength=1
	EntityID string `json:"entityId"`

	// Assistants are the assistants whose exposure flag is managed. Other
	// assistants are never touched.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:items:Enum=conversation;cloud.google_assistant;cloud.alexa
	// +listType=set
	Assistants []string `json:"assistants"`

	// Expose exposes (true) or hides (false) the entity for every listed
	// assistant.
	Expose bool `json:"expose"`
}

// EntityExposureObservation are the observable fields of an EntityExposure.
type EntityExposureObservation struct {
	// EntityID is the observed entity_id.
	EntityID string `json:"entityId,omitempty"`
	// ExposedAssistants lists the assistants to which the entity is currently
	// exposed (Home Assistant only reports truthy entries; absent means false).
	ExposedAssistants []string `json:"exposedAssistants,omitempty"`
}

// An EntityExposureSpec defines the desired state of an EntityExposure.
type EntityExposureSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              EntityExposureParameters `json:"forProvider"`
}

// An EntityExposureStatus represents the observed state of an EntityExposure.
type EntityExposureStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          EntityExposureObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="EXPOSE",type="boolean",JSONPath=".spec.forProvider.expose"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,homeassistant}
// An EntityExposure manages the Assist exposure flags of one entity for the
// listed assistants.
type EntityExposure struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   EntityExposureSpec   `json:"spec"`
	Status EntityExposureStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EntityExposureList contains a list of EntityExposure.
type EntityExposureList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []EntityExposure `json:"items"`
}

// EntityExposure type metadata.
var (
	EntityExposureKind             = reflect.TypeOf(EntityExposure{}).Name()
	EntityExposureGroupKind        = schema.GroupKind{Group: Group, Kind: EntityExposureKind}.String()
	EntityExposureKindAPIVersion   = EntityExposureKind + "." + SchemeGroupVersion.String()
	EntityExposureGroupVersionKind = SchemeGroupVersion.WithKind(EntityExposureKind)
)
