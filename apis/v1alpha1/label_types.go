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

// LabelParameters are the configurable fields of a Label.
type LabelParameters struct {
	// Name is the label name. Names are unique in Home Assistant.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Color is the label color (hex color or a supported theme color name).
	// +optional
	Color *string `json:"color,omitempty"`

	// Description is the label description.
	// +optional
	Description *string `json:"description,omitempty"`

	// Icon is the label icon, e.g. "mdi:tag".
	// +optional
	Icon *string `json:"icon,omitempty"`
}

// LabelObservation are the observable fields of a Label.
type LabelObservation struct {
	// LabelID is the Home Assistant label_id.
	LabelID string `json:"labelId,omitempty"`
	// Name is the observed label name.
	Name string `json:"name,omitempty"`
	// Color is the observed label color, if any.
	Color *string `json:"color,omitempty"`
	// Description is the observed label description, if any.
	Description *string `json:"description,omitempty"`
	// Icon is the observed label icon, if any.
	Icon *string `json:"icon,omitempty"`
}

// A LabelSpec defines the desired state of a Label.
type LabelSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              LabelParameters `json:"forProvider"`
}

// A LabelStatus represents the observed state of a Label.
type LabelStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          LabelObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=labels,singular=label,categories={crossplane,managed,homeassistant}
// A Label manages an entry of the Home Assistant label registry.
type Label struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   LabelSpec   `json:"spec"`
	Status LabelStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LabelList contains a list of Label.
type LabelList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Label `json:"items"`
}

// Label type metadata.
var (
	LabelKind             = reflect.TypeOf(Label{}).Name()
	LabelGroupKind        = schema.GroupKind{Group: Group, Kind: LabelKind}.String()
	LabelKindAPIVersion   = LabelKind + "." + SchemeGroupVersion.String()
	LabelGroupVersionKind = SchemeGroupVersion.WithKind(LabelKind)
)
