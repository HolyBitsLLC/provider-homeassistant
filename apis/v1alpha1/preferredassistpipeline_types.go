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

// PreferredAssistPipelineParameters are the configurable fields of a
// PreferredAssistPipeline.
type PreferredAssistPipelineParameters struct {
	// PipelineID is the ID of the pipeline to set as Home Assistant's preferred
	// Assist pipeline.
	// +kubebuilder:validation:MinLength=1
	PipelineID string `json:"pipelineId"`
}

// PreferredAssistPipelineObservation are the observable fields of a
// PreferredAssistPipeline.
type PreferredAssistPipelineObservation struct {
	// PipelineID is the currently preferred pipeline ID.
	PipelineID string `json:"pipelineId,omitempty"`
	// Name is the name of the currently preferred pipeline.
	Name string `json:"name,omitempty"`
}

// A PreferredAssistPipelineSpec defines the desired state of a
// PreferredAssistPipeline.
type PreferredAssistPipelineSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              PreferredAssistPipelineParameters `json:"forProvider"`
}

// A PreferredAssistPipelineStatus represents the observed state of a
// PreferredAssistPipeline.
type PreferredAssistPipelineStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          PreferredAssistPipelineObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="PIPELINE-ID",type="string",JSONPath=".spec.forProvider.pipelineId"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,homeassistant}
// A PreferredAssistPipeline selects Home Assistant's singleton preferred Assist
// pipeline. Deleting it does not change which pipeline is preferred.
type PreferredAssistPipeline struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PreferredAssistPipelineSpec   `json:"spec"`
	Status PreferredAssistPipelineStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// PreferredAssistPipelineList contains a list of PreferredAssistPipeline.
type PreferredAssistPipelineList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []PreferredAssistPipeline `json:"items"`
}

// PreferredAssistPipeline type metadata.
var (
	PreferredAssistPipelineKind             = reflect.TypeOf(PreferredAssistPipeline{}).Name()
	PreferredAssistPipelineGroupKind        = schema.GroupKind{Group: Group, Kind: PreferredAssistPipelineKind}.String()
	PreferredAssistPipelineKindAPIVersion   = PreferredAssistPipelineKind + "." + SchemeGroupVersion.String()
	PreferredAssistPipelineGroupVersionKind = SchemeGroupVersion.WithKind(PreferredAssistPipelineKind)
)
