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

// ScriptParameters are the configurable fields of a Script.
type ScriptParameters struct {
	// ConfigID is the Home Assistant script object_id (slug) used as the key in
	// scripts.yaml. It is also the external-name. Home Assistant rejects
	// malformed slugs, reserved object ids (turn_on, turn_off, toggle, reload),
	// and invalid script configs.
	// +kubebuilder:validation:MinLength=1
	ConfigID string `json:"configId"`

	// Config is the full script configuration object (alias, sequence, fields,
	// mode, variables, ...). It is user-authored and may contain arbitrary
	// data; it is never copied to status, events, or logs. Comparison is
	// semantic and accounts for Home Assistant's legacy action key rewrite
	// (service -> action).
	// +kubebuilder:validation:Type=object
	Config apiextensionsv1.JSON `json:"config"`
}

// ScriptObservation are the observable fields of a Script.
type ScriptObservation struct {
	// ConfigID is the observed Home Assistant script config key.
	ConfigID string `json:"configId,omitempty"`
	// Alias is the observed script alias, if any.
	Alias string `json:"alias,omitempty"`
	// Description is the observed script description, if any.
	Description string `json:"description,omitempty"`
}

// A ScriptSpec defines the desired state of a Script.
type ScriptSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              ScriptParameters `json:"forProvider"`
}

// A ScriptStatus represents the observed state of a Script.
type ScriptStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          ScriptObservation `json:"atProvider,omitempty"`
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
// +kubebuilder:resource:scope=Namespaced,path=scripts,singular=script,categories={crossplane,managed,homeassistant}
// A Script manages a script in Home Assistant's YAML-backed config store
// through /api/config/script/config/{config_key}.
type Script struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ScriptSpec   `json:"spec"`
	Status ScriptStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ScriptList contains a list of Script.
type ScriptList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Script `json:"items"`
}

// Script type metadata.
var (
	ScriptKind             = reflect.TypeOf(Script{}).Name()
	ScriptGroupKind        = schema.GroupKind{Group: Group, Kind: ScriptKind}.String()
	ScriptKindAPIVersion   = ScriptKind + "." + SchemeGroupVersion.String()
	ScriptGroupVersionKind = SchemeGroupVersion.WithKind(ScriptKind)
)
