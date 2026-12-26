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

// ExposeNewEntitiesParameters are the configurable fields of an
// ExposeNewEntities setting.
type ExposeNewEntitiesParameters struct {
	// Assistant is the Assist assistant whose "expose new entities" setting
	// is managed. It is also the external-name.
	// +kubebuilder:validation:Enum=conversation;cloud.google_assistant;cloud.alexa
	Assistant string `json:"assistant"`

	// ExposeNew controls whether newly added entities are automatically
	// exposed to the assistant.
	ExposeNew bool `json:"exposeNew"`
}

// ExposeNewEntitiesObservation are the observable fields of an
// ExposeNewEntities setting.
type ExposeNewEntitiesObservation struct {
	// Assistant is the observed assistant.
	Assistant string `json:"assistant,omitempty"`
	// ExposeNew is the observed expose-new-entities setting.
	ExposeNew bool `json:"exposeNew,omitempty"`
}

// An ExposeNewEntitiesSpec defines the desired state of an ExposeNewEntities
// setting.
type ExposeNewEntitiesSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              ExposeNewEntitiesParameters `json:"forProvider"`
}

// An ExposeNewEntitiesStatus represents the observed state of an
// ExposeNewEntities setting.
type ExposeNewEntitiesStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          ExposeNewEntitiesObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="ASSISTANT",type="string",JSONPath=".spec.forProvider.assistant"
// +kubebuilder:printcolumn:name="EXPOSE-NEW",type="boolean",JSONPath=".spec.forProvider.exposeNew"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=exposenewentities,singular=exposenewentities,categories={crossplane,managed,homeassistant}
// An ExposeNewEntities manages the singleton "expose new entities" setting for
// one Home Assistant Assist assistant. Delete is a no-op and leaves the
// setting unchanged.
type ExposeNewEntities struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ExposeNewEntitiesSpec   `json:"spec"`
	Status ExposeNewEntitiesStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ExposeNewEntitiesList contains a list of ExposeNewEntities.
type ExposeNewEntitiesList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ExposeNewEntities `json:"items"`
}

// ExposeNewEntities type metadata.
var (
	ExposeNewEntitiesKind             = reflect.TypeOf(ExposeNewEntities{}).Name()
	ExposeNewEntitiesGroupKind        = schema.GroupKind{Group: Group, Kind: ExposeNewEntitiesKind}.String()
	ExposeNewEntitiesKindAPIVersion   = ExposeNewEntitiesKind + "." + SchemeGroupVersion.String()
	ExposeNewEntitiesGroupVersionKind = SchemeGroupVersion.WithKind(ExposeNewEntitiesKind)
)
