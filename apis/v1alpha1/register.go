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

	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

// Package type metadata.
const (
	Group   = "homeassistant.holybitsllc.io"
	Version = "v1alpha1"
)

var (
	// SchemeGroupVersion is group version used to register these objects.
	SchemeGroupVersion = schema.GroupVersion{Group: Group, Version: Version}

	// SchemeBuilder is used to add go types to the GroupVersionKind scheme.
	SchemeBuilder = &scheme.Builder{GroupVersion: SchemeGroupVersion}
)

// ProviderConfig type metadata.
var (
	ProviderConfigKind             = reflect.TypeOf(ProviderConfig{}).Name()
	ProviderConfigGroupKind        = schema.GroupKind{Group: Group, Kind: ProviderConfigKind}.String()
	ProviderConfigGroupVersionKind = SchemeGroupVersion.WithKind(ProviderConfigKind)
)

// ProviderConfigUsage type metadata.
var (
	ProviderConfigUsageKind             = reflect.TypeOf(ProviderConfigUsage{}).Name()
	ProviderConfigUsageGroupVersionKind = SchemeGroupVersion.WithKind(ProviderConfigUsageKind)

	ProviderConfigUsageListKind             = reflect.TypeOf(ProviderConfigUsageList{}).Name()
	ProviderConfigUsageListGroupVersionKind = SchemeGroupVersion.WithKind(ProviderConfigUsageListKind)
)

// ClusterProviderConfig type metadata.
var (
	ClusterProviderConfigKind             = reflect.TypeOf(ClusterProviderConfig{}).Name()
	ClusterProviderConfigGroupKind        = schema.GroupKind{Group: Group, Kind: ClusterProviderConfigKind}.String()
	ClusterProviderConfigGroupVersionKind = SchemeGroupVersion.WithKind(ClusterProviderConfigKind)
)

// ClusterProviderConfigUsage type metadata.
var (
	ClusterProviderConfigUsageKind             = reflect.TypeOf(ClusterProviderConfigUsage{}).Name()
	ClusterProviderConfigUsageGroupVersionKind = SchemeGroupVersion.WithKind(ClusterProviderConfigUsageKind)

	ClusterProviderConfigUsageListKind             = reflect.TypeOf(ClusterProviderConfigUsageList{}).Name()
	ClusterProviderConfigUsageListGroupVersionKind = SchemeGroupVersion.WithKind(ClusterProviderConfigUsageListKind)
)

func init() {
	SchemeBuilder.Register(&ProviderConfig{}, &ProviderConfigList{})
	SchemeBuilder.Register(&ProviderConfigUsage{}, &ProviderConfigUsageList{})
	SchemeBuilder.Register(&ClusterProviderConfig{}, &ClusterProviderConfigList{})
	SchemeBuilder.Register(&ClusterProviderConfigUsage{}, &ClusterProviderConfigUsageList{})
	SchemeBuilder.Register(&Integration{}, &IntegrationList{})
	SchemeBuilder.Register(&IntegrationOptions{}, &IntegrationOptionsList{})
	SchemeBuilder.Register(&AssistPipeline{}, &AssistPipelineList{})
	SchemeBuilder.Register(&PreferredAssistPipeline{}, &PreferredAssistPipelineList{})
	SchemeBuilder.Register(&EntityExposure{}, &EntityExposureList{})
	SchemeBuilder.Register(&User{}, &UserList{})
	SchemeBuilder.Register(&Area{}, &AreaList{})
	SchemeBuilder.Register(&LongLivedToken{}, &LongLivedTokenList{})
	SchemeBuilder.Register(&EntitySettings{}, &EntitySettingsList{})
	SchemeBuilder.Register(&DeviceSettings{}, &DeviceSettingsList{})
	SchemeBuilder.Register(&Floor{}, &FloorList{})
	SchemeBuilder.Register(&Label{}, &LabelList{})
	SchemeBuilder.Register(&ExposeNewEntities{}, &ExposeNewEntitiesList{})
	SchemeBuilder.Register(&IntegrationSubentry{}, &IntegrationSubentryList{})
	SchemeBuilder.Register(&InputBoolean{}, &InputBooleanList{})
	SchemeBuilder.Register(&InputButton{}, &InputButtonList{})
	SchemeBuilder.Register(&InputDatetime{}, &InputDatetimeList{})
	SchemeBuilder.Register(&InputNumber{}, &InputNumberList{})
	SchemeBuilder.Register(&InputSelect{}, &InputSelectList{})
	SchemeBuilder.Register(&InputText{}, &InputTextList{})
	SchemeBuilder.Register(&Counter{}, &CounterList{})
	SchemeBuilder.Register(&Timer{}, &TimerList{})
	SchemeBuilder.Register(&Schedule{}, &ScheduleList{})
	SchemeBuilder.Register(&Automation{}, &AutomationList{})
	SchemeBuilder.Register(&Script{}, &ScriptList{})
	SchemeBuilder.Register(&Scene{}, &SceneList{})
	SchemeBuilder.Register(&Person{}, &PersonList{})
	SchemeBuilder.Register(&EntityLabel{}, &EntityLabelList{})
	SchemeBuilder.Register(&DeviceLabel{}, &DeviceLabelList{})
	SchemeBuilder.Register(&Dashboard{}, &DashboardList{})
	SchemeBuilder.Register(&LovelaceResource{}, &LovelaceResourceList{})
	SchemeBuilder.Register(&EnergyPreferences{}, &EnergyPreferencesList{})
}
