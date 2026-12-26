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

// EntitySettingsParameters are the configurable fields of an EntitySettings.
// Only fields present in the spec are managed; omitted fields are never sent
// to Home Assistant.
type EntitySettingsParameters struct {
	// EntityID is the entity_id of the existing Home Assistant entity, e.g.
	// "light.kitchen". It is also the external-name.
	// +kubebuilder:validation:MinLength=1
	EntityID string `json:"entityId"`

	// Name overrides the entity name. An empty string clears the override.
	// +optional
	Name *string `json:"name,omitempty"`

	// Icon overrides the entity icon. An empty string clears the override.
	// +optional
	Icon *string `json:"icon,omitempty"`

	// AreaID assigns the entity to an area. An empty string clears the area.
	// +optional
	AreaID *string `json:"areaId,omitempty"`

	// Labels is the complete list of label IDs assigned to the entity. An
	// explicit empty list clears all labels; omit the field to leave labels
	// unmanaged.
	// +optional
	Labels []string `json:"labels,omitempty"`

	// Aliases is the complete list of plain-string aliases for the entity. An
	// explicit empty list clears aliases; omit the field to leave aliases
	// unmanaged. Computed-name alias entries shown as null by Home Assistant
	// are not preserved when aliases are managed.
	// +optional
	Aliases []string `json:"aliases,omitempty"`

	// Hidden hides (true) or unhides (false) the entity for the user.
	// +optional
	Hidden *bool `json:"hidden,omitempty"`

	// Disabled disables (true) or enables (false) the entity for the user.
	// Home Assistant may require a config entry reload or restart.
	// +optional
	Disabled *bool `json:"disabled,omitempty"`
}

// EntitySettingsObservation are the observable fields of an EntitySettings.
type EntitySettingsObservation struct {
	// EntityID is the observed entity_id.
	EntityID string `json:"entityId,omitempty"`
	// RegistryID is the Home Assistant entity registry ID.
	RegistryID string `json:"registryId,omitempty"`
	// Platform is the integration platform that owns the entity.
	Platform string `json:"platform,omitempty"`
	// OriginalName is the integration-provided entity name.
	OriginalName string `json:"originalName,omitempty"`
	// Name is the observed name override, if any.
	Name *string `json:"name,omitempty"`
	// Icon is the observed icon override, if any.
	Icon *string `json:"icon,omitempty"`
	// AreaID is the observed area assignment, if any.
	AreaID *string `json:"areaId,omitempty"`
	// Labels are the observed entity label IDs.
	Labels []string `json:"labels,omitempty"`
	// Aliases are the observed plain-string entity aliases.
	Aliases []string `json:"aliases,omitempty"`
	// Hidden reports whether the entity is hidden.
	Hidden *bool `json:"hidden,omitempty"`
	// Disabled reports whether the entity is disabled.
	Disabled *bool `json:"disabled,omitempty"`
}

// An EntitySettingsSpec defines the desired state of an EntitySettings.
type EntitySettingsSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              EntitySettingsParameters `json:"forProvider"`
}

// An EntitySettingsStatus represents the observed state of an EntitySettings.
type EntitySettingsStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          EntitySettingsObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="ENTITY-ID",type="string",JSONPath=".spec.forProvider.entityId"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=entitysettings,singular=entitysettings,categories={crossplane,managed,homeassistant}
// An EntitySettings manages registry overrides of an existing Home Assistant
// entity. Delete is a no-op and leaves the entity and its overrides unchanged.
type EntitySettings struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   EntitySettingsSpec   `json:"spec"`
	Status EntitySettingsStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EntitySettingsList contains a list of EntitySettings.
type EntitySettingsList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []EntitySettings `json:"items"`
}

// EntitySettings type metadata.
var (
	EntitySettingsKind             = reflect.TypeOf(EntitySettings{}).Name()
	EntitySettingsGroupKind        = schema.GroupKind{Group: Group, Kind: EntitySettingsKind}.String()
	EntitySettingsKindAPIVersion   = EntitySettingsKind + "." + SchemeGroupVersion.String()
	EntitySettingsGroupVersionKind = SchemeGroupVersion.WithKind(EntitySettingsKind)
)
