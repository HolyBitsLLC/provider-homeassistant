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

// EntityLabelParameters are the configurable fields of an EntityLabel.
type EntityLabelParameters struct {
	// EntityID is the entity registry entity_id (for example light.kitchen).
	// Immutable; external-name is <entityId>/<labelId>.
	// +kubebuilder:validation:MinLength=1
	EntityID string `json:"entityId"`
	// LabelID is the label_id to attach to the entity. Immutable; external-name
	// is <entityId>/<labelId>.
	// +kubebuilder:validation:MinLength=1
	LabelID string `json:"labelId"`
}

// EntityLabelObservation are the observable fields of an EntityLabel.
type EntityLabelObservation struct {
	// EntityID is the observed entity_id.
	EntityID string `json:"entityId,omitempty"`
	// LabelID is the observed label_id.
	LabelID string `json:"labelId,omitempty"`
	// Labels are all label IDs currently attached to the entity.
	Labels []string `json:"labels,omitempty"`
}

// An EntityLabelSpec defines the desired state of an EntityLabel.
type EntityLabelSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              EntityLabelParameters `json:"forProvider"`
}

// An EntityLabelStatus represents the observed state of an EntityLabel.
type EntityLabelStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          EntityLabelObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="ENTITY-ID",type="string",JSONPath=".spec.forProvider.entityId"
// +kubebuilder:printcolumn:name="LABEL-ID",type="string",JSONPath=".spec.forProvider.labelId"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=entitylabels,singular=entitylabel,categories={crossplane,managed,homeassistant}
// An EntityLabel manages the presence of one label on an existing Home Assistant
// entity, preserving all other labels on that entity.
type EntityLabel struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   EntityLabelSpec   `json:"spec"`
	Status EntityLabelStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EntityLabelList contains a list of EntityLabel.
type EntityLabelList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []EntityLabel `json:"items"`
}

// EntityLabel type metadata.
var (
	EntityLabelKind             = reflect.TypeOf(EntityLabel{}).Name()
	EntityLabelGroupKind        = schema.GroupKind{Group: Group, Kind: EntityLabelKind}.String()
	EntityLabelKindAPIVersion   = EntityLabelKind + "." + SchemeGroupVersion.String()
	EntityLabelGroupVersionKind = SchemeGroupVersion.WithKind(EntityLabelKind)
)
