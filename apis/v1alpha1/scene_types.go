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

// SceneParameters are the configurable fields of a Scene.
type SceneParameters struct {
	// ConfigID is the Home Assistant scene config key (the "id" value in
	// scenes.yaml). It is also the external-name. Home Assistant's config
	// endpoint writes the posted config's "id"; the provider inserts this value
	// when config.id is omitted and rejects a config.id that differs.
	// +kubebuilder:validation:MinLength=1
	ConfigID string `json:"configId"`

	// Config is the full scene configuration object (name, entities, ...). It
	// is user-authored and may contain arbitrary data; it is never copied to
	// status, events, or logs. Comparison is semantic against Home Assistant's
	// stored config.
	// +kubebuilder:validation:Type=object
	Config apiextensionsv1.JSON `json:"config"`
}

// SceneObservation are the observable fields of a Scene.
type SceneObservation struct {
	// ConfigID is the observed Home Assistant scene config key.
	ConfigID string `json:"configId,omitempty"`
	// Name is the observed scene name, if any.
	Name string `json:"name,omitempty"`
}

// A SceneSpec defines the desired state of a Scene.
type SceneSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              SceneParameters `json:"forProvider"`
}

// A SceneStatus represents the observed state of a Scene.
type SceneStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          SceneObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="CONFIG-ID",type="string",JSONPath=".spec.forProvider.configId"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".status.atProvider.name"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=scenes,singular=scene,categories={crossplane,managed,homeassistant}
// A Scene manages a scene in Home Assistant's YAML-backed config store through
// /api/config/scene/config/{config_key}.
type Scene struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SceneSpec   `json:"spec"`
	Status SceneStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SceneList contains a list of Scene.
type SceneList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Scene `json:"items"`
}

// Scene type metadata.
var (
	SceneKind             = reflect.TypeOf(Scene{}).Name()
	SceneGroupKind        = schema.GroupKind{Group: Group, Kind: SceneKind}.String()
	SceneKindAPIVersion   = SceneKind + "." + SchemeGroupVersion.String()
	SceneGroupVersionKind = SchemeGroupVersion.WithKind(SceneKind)
)
