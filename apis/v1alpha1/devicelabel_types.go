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

// DeviceLabelParameters are the configurable fields of a DeviceLabel.
type DeviceLabelParameters struct {
	// DeviceID is the device registry device id. Immutable; external-name is
	// <deviceId>/<labelId>.
	// +kubebuilder:validation:MinLength=1
	DeviceID string `json:"deviceId"`
	// LabelID is the label_id to attach to the device. Immutable; external-name
	// is <deviceId>/<labelId>.
	// +kubebuilder:validation:MinLength=1
	LabelID string `json:"labelId"`
}

// DeviceLabelObservation are the observable fields of a DeviceLabel.
type DeviceLabelObservation struct {
	// DeviceID is the observed device id.
	DeviceID string `json:"deviceId,omitempty"`
	// LabelID is the observed label_id.
	LabelID string `json:"labelId,omitempty"`
	// Labels are all label IDs currently attached to the device.
	Labels []string `json:"labels,omitempty"`
}

// A DeviceLabelSpec defines the desired state of a DeviceLabel.
type DeviceLabelSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              DeviceLabelParameters `json:"forProvider"`
}

// A DeviceLabelStatus represents the observed state of a DeviceLabel.
type DeviceLabelStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          DeviceLabelObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="DEVICE-ID",type="string",JSONPath=".spec.forProvider.deviceId"
// +kubebuilder:printcolumn:name="LABEL-ID",type="string",JSONPath=".spec.forProvider.labelId"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=devicelabels,singular=devicelabel,categories={crossplane,managed,homeassistant}
// A DeviceLabel manages the presence of one label on an existing Home Assistant
// device, preserving all other labels on that device.
type DeviceLabel struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   DeviceLabelSpec   `json:"spec"`
	Status DeviceLabelStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// DeviceLabelList contains a list of DeviceLabel.
type DeviceLabelList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DeviceLabel `json:"items"`
}

// DeviceLabel type metadata.
var (
	DeviceLabelKind             = reflect.TypeOf(DeviceLabel{}).Name()
	DeviceLabelGroupKind        = schema.GroupKind{Group: Group, Kind: DeviceLabelKind}.String()
	DeviceLabelKindAPIVersion   = DeviceLabelKind + "." + SchemeGroupVersion.String()
	DeviceLabelGroupVersionKind = SchemeGroupVersion.WithKind(DeviceLabelKind)
)
