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

// AssistPipelineParameters are the configurable fields of an AssistPipeline.
//
// +kubebuilder:validation:XValidation:rule="has(self.sttEngine) == has(self.sttLanguage)",message="sttEngine and sttLanguage must be specified together"
// +kubebuilder:validation:XValidation:rule="has(self.ttsEngine) == has(self.ttsLanguage)",message="ttsEngine and ttsLanguage must be specified together"
// +kubebuilder:validation:XValidation:rule="!has(self.sttEngine) || size(self.sttEngine) > 0",message="sttEngine must not be empty"
// +kubebuilder:validation:XValidation:rule="!has(self.sttLanguage) || size(self.sttLanguage) > 0",message="sttLanguage must not be empty"
// +kubebuilder:validation:XValidation:rule="!has(self.ttsEngine) || size(self.ttsEngine) > 0",message="ttsEngine must not be empty"
// +kubebuilder:validation:XValidation:rule="!has(self.ttsLanguage) || size(self.ttsLanguage) > 0",message="ttsLanguage must not be empty"
type AssistPipelineParameters struct {
	// Name of the pipeline.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Language is the pipeline language, e.g. "en".
	// +kubebuilder:validation:MinLength=1
	Language string `json:"language"`

	// ConversationEngine is the conversation agent engine ID.
	// +kubebuilder:validation:MinLength=1
	ConversationEngine string `json:"conversationEngine"`

	// ConversationLanguage is the language used by the conversation agent.
	// +kubebuilder:validation:MinLength=1
	ConversationLanguage string `json:"conversationLanguage"`

	// STTEngine is the speech-to-text engine ID. Must be paired with STTLanguage.
	// +optional
	STTEngine *string `json:"sttEngine,omitempty"`

	// STTLanguage is the speech-to-text language. Must be paired with STTEngine.
	// +optional
	STTLanguage *string `json:"sttLanguage,omitempty"`

	// TTSEngine is the text-to-speech engine ID. Must be paired with TTSLanguage.
	// +optional
	TTSEngine *string `json:"ttsEngine,omitempty"`

	// TTSLanguage is the text-to-speech language. Must be paired with TTSEngine.
	// +optional
	TTSLanguage *string `json:"ttsLanguage,omitempty"`

	// TTSVoice is the text-to-speech voice.
	// +optional
	TTSVoice *string `json:"ttsVoice,omitempty"`

	// WakeWordEntity is the wake word entity ID.
	// +optional
	WakeWordEntity *string `json:"wakeWordEntity,omitempty"`

	// WakeWordID is the wake word ID.
	// +optional
	WakeWordID *string `json:"wakeWordId,omitempty"`

	// PreferLocalIntents prefers local intent handling before the conversation
	// agent. Defaults to false.
	// +optional
	PreferLocalIntents *bool `json:"preferLocalIntents,omitempty"`
}

// AssistPipelineObservation are the observable fields of an AssistPipeline.
type AssistPipelineObservation struct {
	// PipelineID is the Home Assistant pipeline ULID.
	PipelineID string `json:"pipelineId,omitempty"`
	// Preferred reports whether this is the preferred pipeline.
	Preferred bool `json:"preferred,omitempty"`
	// Name is the observed pipeline name.
	Name string `json:"name,omitempty"`
	// Language is the observed pipeline language.
	Language string `json:"language,omitempty"`
	// ConversationEngine is the observed conversation agent engine ID.
	ConversationEngine string `json:"conversationEngine,omitempty"`
	// ConversationLanguage is the observed conversation language.
	ConversationLanguage string `json:"conversationLanguage,omitempty"`
	// STTEngine is the observed speech-to-text engine ID, if any.
	STTEngine *string `json:"sttEngine,omitempty"`
	// STTLanguage is the observed speech-to-text language, if any.
	STTLanguage *string `json:"sttLanguage,omitempty"`
	// TTSEngine is the observed text-to-speech engine ID, if any.
	TTSEngine *string `json:"ttsEngine,omitempty"`
	// TTSLanguage is the observed text-to-speech language, if any.
	TTSLanguage *string `json:"ttsLanguage,omitempty"`
	// TTSVoice is the observed text-to-speech voice, if any.
	TTSVoice *string `json:"ttsVoice,omitempty"`
	// WakeWordEntity is the observed wake word entity ID, if any.
	WakeWordEntity *string `json:"wakeWordEntity,omitempty"`
	// WakeWordID is the observed wake word ID, if any.
	WakeWordID *string `json:"wakeWordId,omitempty"`
	// PreferLocalIntents is the observed prefer_local_intents value.
	PreferLocalIntents bool `json:"preferLocalIntents,omitempty"`
}

// An AssistPipelineSpec defines the desired state of an AssistPipeline.
type AssistPipelineSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              AssistPipelineParameters `json:"forProvider"`
}

// An AssistPipelineStatus represents the observed state of an AssistPipeline.
type AssistPipelineStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          AssistPipelineObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="NAME",type="string",JSONPath=".spec.forProvider.name"
// +kubebuilder:printcolumn:name="PREFERRED",type="boolean",JSONPath=".status.atProvider.preferred"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,homeassistant}
// An AssistPipeline manages a Home Assistant Assist pipeline.
type AssistPipeline struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AssistPipelineSpec   `json:"spec"`
	Status AssistPipelineStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AssistPipelineList contains a list of AssistPipeline.
type AssistPipelineList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AssistPipeline `json:"items"`
}

// AssistPipeline type metadata.
var (
	AssistPipelineKind             = reflect.TypeOf(AssistPipeline{}).Name()
	AssistPipelineGroupKind        = schema.GroupKind{Group: Group, Kind: AssistPipelineKind}.String()
	AssistPipelineKindAPIVersion   = AssistPipelineKind + "." + SchemeGroupVersion.String()
	AssistPipelineGroupVersionKind = SchemeGroupVersion.WithKind(AssistPipelineKind)
)
