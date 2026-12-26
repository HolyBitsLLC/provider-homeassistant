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

// LovelaceResourceParameters are the configurable fields of a
// LovelaceResource.
type LovelaceResourceParameters struct {
	// URL is the resource URL (for example /local/community-card.js or
	// /hacsfiles/file.js). Home Assistant only validates that it is a string.
	// +kubebuilder:validation:MinLength=1
	URL string `json:"url"`

	// ResType is the Lovelace resource type: js, css, module, or html. Verified
	// against Home Assistant 2026.12 const.py RESOURCE_TYPES; this is the
	// "res_type" field of lovelace/resources/create and update.
	// +kubebuilder:validation:Enum=js;css;module;html
	ResType string `json:"resType"`
}

// LovelaceResourceObservation are the observable fields of a
// LovelaceResource.
type LovelaceResourceObservation struct {
	// ID is the Home Assistant storage resource id (generated on create).
	ID string `json:"id,omitempty"`
	// URL is the observed resource URL.
	URL string `json:"url,omitempty"`
	// ResType is the observed resource type (Home Assistant's "type" field).
	ResType string `json:"resType,omitempty"`
}

// A LovelaceResourceSpec defines the desired state of a LovelaceResource.
type LovelaceResourceSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              LovelaceResourceParameters `json:"forProvider"`
}

// A LovelaceResourceStatus represents the observed state of a
// LovelaceResource.
type LovelaceResourceStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          LovelaceResourceObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="URL",type="string",JSONPath=".spec.forProvider.url"
// +kubebuilder:printcolumn:name="TYPE",type="string",JSONPath=".spec.forProvider.resType"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=lovelaceresources,singular=lovelaceresource,categories={crossplane,managed,homeassistant}
// A LovelaceResource manages a storage-mode Lovelace resource through
// lovelace/resources/*. YAML resource_mode is read-only and rejected.
type LovelaceResource struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   LovelaceResourceSpec   `json:"spec"`
	Status LovelaceResourceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LovelaceResourceList contains a list of LovelaceResource.
type LovelaceResourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LovelaceResource `json:"items"`
}

// LovelaceResource type metadata.
var (
	LovelaceResourceKind             = reflect.TypeOf(LovelaceResource{}).Name()
	LovelaceResourceGroupKind        = schema.GroupKind{Group: Group, Kind: LovelaceResourceKind}.String()
	LovelaceResourceKindAPIVersion   = LovelaceResourceKind + "." + SchemeGroupVersion.String()
	LovelaceResourceGroupVersionKind = SchemeGroupVersion.WithKind(LovelaceResourceKind)
)
