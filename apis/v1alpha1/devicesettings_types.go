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

// DeviceSettingsParameters are the configurable fields of a DeviceSettings.
// Only fields present in the spec are managed; omitted fields are never sent
// to Home Assistant.
type DeviceSettingsParameters struct {
	// DeviceID is the ID of the existing Home Assistant device. It is also the
	// external-name.
	// +kubebuilder:validation:MinLength=1
	DeviceID string `json:"deviceId"`

	// NameByUser overrides the device name. An empty string clears the
	// override.
	// +optional
	NameByUser *string `json:"nameByUser,omitempty"`

	// AreaID assigns the device to an area. An empty string clears the area.
	// +optional
	AreaID *string `json:"areaId,omitempty"`

	// Labels is the complete list of label IDs assigned to the device. An
	// explicit empty list clears all labels; omit the field to leave labels
	// unmanaged.
	// +optional
	Labels []string `json:"labels,omitempty"`

	// Disabled disables (true) or enables (false) the device for the user.
	// +optional
	Disabled *bool `json:"disabled,omitempty"`
}

// DeviceSettingsObservation are the observable fields of a DeviceSettings.
type DeviceSettingsObservation struct {
	// DeviceID is the observed device ID.
	DeviceID string `json:"deviceId,omitempty"`
	// Name is the integration-provided device name.
	Name string `json:"name,omitempty"`
	// NameByUser is the observed user name override, if any.
	NameByUser *string `json:"nameByUser,omitempty"`
	// AreaID is the observed area assignment, if any.
	AreaID *string `json:"areaId,omitempty"`
	// Labels are the observed device label IDs.
	Labels []string `json:"labels,omitempty"`
	// Disabled reports whether the device is disabled.
	Disabled *bool `json:"disabled,omitempty"`
}

// A DeviceSettingsSpec defines the desired state of a DeviceSettings.
type DeviceSettingsSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              DeviceSettingsParameters `json:"forProvider"`
}

// A DeviceSettingsStatus represents the observed state of a DeviceSettings.
type DeviceSettingsStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          DeviceSettingsObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="DEVICE-ID",type="string",JSONPath=".spec.forProvider.deviceId"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=devicesettings,singular=devicesettings,categories={crossplane,managed,homeassistant}
// A DeviceSettings manages registry overrides of an existing Home Assistant
// device. Delete is a no-op and leaves the device and its overrides unchanged.
type DeviceSettings struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   DeviceSettingsSpec   `json:"spec"`
	Status DeviceSettingsStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// DeviceSettingsList contains a list of DeviceSettings.
type DeviceSettingsList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DeviceSettings `json:"items"`
}

// DeviceSettings type metadata.
var (
	DeviceSettingsKind             = reflect.TypeOf(DeviceSettings{}).Name()
	DeviceSettingsGroupKind        = schema.GroupKind{Group: Group, Kind: DeviceSettingsKind}.String()
	DeviceSettingsKindAPIVersion   = DeviceSettingsKind + "." + SchemeGroupVersion.String()
	DeviceSettingsGroupVersionKind = SchemeGroupVersion.WithKind(DeviceSettingsKind)
)
