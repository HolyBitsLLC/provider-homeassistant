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

// AutomationParameters are the configurable fields of an Automation.
type AutomationParameters struct {
	// ConfigID is the Home Assistant automation config key (the "id" value in
	// automations.yaml). It is also the external-name. Home Assistant's config
	// endpoint writes the posted config's "id"; the provider inserts this value
	// when config.id is omitted and rejects a config.id that differs.
	// +kubebuilder:validation:MinLength=1
	ConfigID string `json:"configId"`

	// Config is the full automation configuration object (alias, triggers,
	// conditions, actions, mode, variables, ...). It is user-authored and may
	// contain arbitrary data; it is never copied to status, events, or logs.
	// The provider compares it semantically against Home Assistant's stored
	// config, accounting for Home Assistant's legacy-key rewrites (trigger ->
	// triggers, condition -> conditions, action -> actions at the top level and
	// service -> action in actions). Runtime enabled/disabled state is not
	// managed by this resource.
	// +kubebuilder:validation:Type=object
	Config apiextensionsv1.JSON `json:"config"`
}

// AutomationObservation are the observable fields of an Automation. The full
// config is deliberately not echoed into status because it is user-authored
// and may contain arbitrary data.
type AutomationObservation struct {
	// ConfigID is the observed Home Assistant automation config key.
	ConfigID string `json:"configId,omitempty"`
	// Alias is the observed automation alias, if any.
	Alias string `json:"alias,omitempty"`
	// Description is the observed automation description, if any.
	Description string `json:"description,omitempty"`
}

// An AutomationSpec defines the desired state of an Automation.
type AutomationSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              AutomationParameters `json:"forProvider"`
}

// An AutomationStatus represents the observed state of an Automation.
type AutomationStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          AutomationObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="CONFIG-ID",type="string",JSONPath=".spec.forProvider.configId"
// +kubebuilder:printcolumn:name="ALIAS",type="string",JSONPath=".status.atProvider.alias"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=automations,singular=automation,categories={crossplane,managed,homeassistant}
// An Automation manages an automation in Home Assistant's YAML-backed config
// store through /api/config/automation/config/{config_key}.
type Automation struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AutomationSpec   `json:"spec"`
	Status AutomationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AutomationList contains a list of Automation.
type AutomationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Automation `json:"items"`
}

// Automation type metadata.
var (
	AutomationKind             = reflect.TypeOf(Automation{}).Name()
	AutomationGroupKind        = schema.GroupKind{Group: Group, Kind: AutomationKind}.String()
	AutomationKindAPIVersion   = AutomationKind + "." + SchemeGroupVersion.String()
	AutomationGroupVersionKind = SchemeGroupVersion.WithKind(AutomationKind)
)
