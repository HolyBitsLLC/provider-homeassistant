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
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// EnergyPreferencesParameters are the configurable fields of the singleton
// EnergyPreferences resource. Each field is an optional pointer to a list so
// an omitted field is left untouched in Home Assistant, while an explicit empty
// list clears that field. Objects inside the lists are passed through to Home
// Assistant unchanged.
type EnergyPreferencesParameters struct {
	// EnergySources corresponds to energy_sources. Each element is an arbitrary
	// Home Assistant energy source object (grid, solar, home, battery, gas,
	// water). Omitted means not managed.
	// +optional
	EnergySources *[]apiextensionsv1.JSON `json:"energySources,omitempty"`

	// DeviceConsumption corresponds to device_consumption (individual device
	// energy consumption objects). Omitted means not managed.
	// +optional
	DeviceConsumption *[]apiextensionsv1.JSON `json:"deviceConsumption,omitempty"`

	// DeviceConsumptionWater corresponds to device_consumption_water. Omitted
	// means not managed.
	// +optional
	DeviceConsumptionWater *[]apiextensionsv1.JSON `json:"deviceConsumptionWater,omitempty"`

	// DeviceConsumptionGas corresponds to device_consumption_gas. Omitted means
	// not managed.
	// +optional
	DeviceConsumptionGas *[]apiextensionsv1.JSON `json:"deviceConsumptionGas,omitempty"`
}

// EnergyPreferencesObservation are the observable fields of the singleton
// EnergyPreferences resource. Counts and a hash avoid echoing the full
// user-authored preferences into status.
type EnergyPreferencesObservation struct {
	// PreferencesHash is the SHA-256 hex digest of the canonical JSON of the
	// full preferences object observed from energy/get_prefs.
	PreferencesHash string `json:"preferencesHash,omitempty"`
	// EnergySourcesCount is the observed number of energy_sources entries.
	EnergySourcesCount int `json:"energySourcesCount,omitempty"`
	// DeviceConsumptionCount is the observed number of device_consumption entries.
	DeviceConsumptionCount int `json:"deviceConsumptionCount,omitempty"`
	// DeviceConsumptionWaterCount is the observed number of device_consumption_water entries.
	DeviceConsumptionWaterCount int `json:"deviceConsumptionWaterCount,omitempty"`
	// DeviceConsumptionGasCount is the observed number of device_consumption_gas entries.
	DeviceConsumptionGasCount int `json:"deviceConsumptionGasCount,omitempty"`
}

// An EnergyPreferencesSpec defines the desired state of EnergyPreferences.
type EnergyPreferencesSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              EnergyPreferencesParameters `json:"forProvider"`
}

// An EnergyPreferencesStatus represents the observed state of
// EnergyPreferences.
type EnergyPreferencesStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          EnergyPreferencesObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=energypreferences,singular=energypreferences,categories={crossplane,managed,homeassistant}
// EnergyPreferences manages Home Assistant's singleton energy preferences
// through energy/get_prefs and energy/save_prefs. Delete is a no-op.
type EnergyPreferences struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   EnergyPreferencesSpec   `json:"spec"`
	Status EnergyPreferencesStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EnergyPreferencesList contains a list of EnergyPreferences.
type EnergyPreferencesList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []EnergyPreferences `json:"items"`
}

// EnergyPreferences type metadata.
var (
	EnergyPreferencesKind             = reflect.TypeOf(EnergyPreferences{}).Name()
	EnergyPreferencesGroupKind        = schema.GroupKind{Group: Group, Kind: EnergyPreferencesKind}.String()
	EnergyPreferencesKindAPIVersion   = EnergyPreferencesKind + "." + SchemeGroupVersion.String()
	EnergyPreferencesGroupVersionKind = SchemeGroupVersion.WithKind(EnergyPreferencesKind)
)
