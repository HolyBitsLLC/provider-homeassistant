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

// DashboardParameters are the configurable fields of a Dashboard.
type DashboardParameters struct {
	// URLPath is the dashboard url_path and external-name. Home Assistant
	// storage dashboards require a hyphen in url_path unless allow_single_word
	// is passed at create time (this provider does not pass it); YAML dashboards
	// and the built-in default "lovelace" panel cannot be created by this
	// resource. Immutable.
	// +kubebuilder:validation:MinLength=1
	URLPath string `json:"urlPath"`

	// Title is the dashboard title shown in the sidebar.
	// +kubebuilder:validation:MinLength=1
	Title string `json:"title"`

	// Icon is an optional mdi icon. Omitted means not managed (create omits it
	// so Home Assistant uses its default; update does not change it). Set to ""
	// to clear the icon (Home Assistant stores no custom icon).
	// +optional
	Icon *string `json:"icon,omitempty"`

	// ShowInSidebar controls sidebar visibility. Omitted means not managed
	// (Home Assistant defaults to true on create; update preserves it).
	// +optional
	ShowInSidebar *bool `json:"showInSidebar,omitempty"`

	// RequireAdmin restricts dashboard access to admins. Omitted means not
	// managed (Home Assistant defaults to false on create; update preserves it).
	// +optional
	RequireAdmin *bool `json:"requireAdmin,omitempty"`

	// Config is the optional Lovelace dashboard configuration object. When
	// omitted, the provider never creates, modifies, or deletes the dashboard's
	// stored config. When present, the provider saves it via
	// lovelace/config/save and compares it semantically against the stored
	// config; config is user-authored and is never copied to status, events, or
	// logs.
	// +optional
	// +kubebuilder:validation:Type=object
	Config *apiextensionsv1.JSON `json:"config,omitempty"`
}

// DashboardObservation are the observable fields of a Dashboard.
type DashboardObservation struct {
	// ID is the Home Assistant dashboard id (normally equal to urlPath).
	ID string `json:"id,omitempty"`
	// URLPath is the observed dashboard url_path.
	URLPath string `json:"urlPath,omitempty"`
	// Title is the observed dashboard title.
	Title string `json:"title,omitempty"`
	// Icon is the observed custom icon, if any.
	Icon *string `json:"icon,omitempty"`
	// Mode is the observed dashboard mode ("storage" for managed dashboards).
	Mode string `json:"mode,omitempty"`
	// ShowInSidebar is the observed sidebar visibility setting.
	ShowInSidebar bool `json:"showInSidebar,omitempty"`
	// RequireAdmin is the observed admin restriction setting.
	RequireAdmin bool `json:"requireAdmin,omitempty"`
	// ConfigPresent reports whether Home Assistant has a saved Lovelace config
	// for this dashboard.
	ConfigPresent bool `json:"configPresent,omitempty"`
}

// A DashboardSpec defines the desired state of a Dashboard.
type DashboardSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`
	ForProvider              DashboardParameters `json:"forProvider"`
}

// A DashboardStatus represents the observed state of a Dashboard.
type DashboardStatus struct {
	xpv1.ResourceStatus `json:",inline"`
	AtProvider          DashboardObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="EXTERNAL-NAME",type="string",JSONPath=".metadata.annotations.crossplane\\.io/external-name"
// +kubebuilder:printcolumn:name="URL-PATH",type="string",JSONPath=".spec.forProvider.urlPath"
// +kubebuilder:printcolumn:name="TITLE",type="string",JSONPath=".spec.forProvider.title"
// +kubebuilder:printcolumn:name="MODE",type="string",JSONPath=".status.atProvider.mode"
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,path=dashboards,singular=dashboard,categories={crossplane,managed,homeassistant}
// A Dashboard manages a storage-mode Home Assistant Lovelace dashboard and,
// optionally, its dashboard config via lovelace/dashboards/* and
// lovelace/config*. YAML dashboards are read-only and rejected.
type Dashboard struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   DashboardSpec   `json:"spec"`
	Status DashboardStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// DashboardList contains a list of Dashboard.
type DashboardList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Dashboard `json:"items"`
}

// Dashboard type metadata.
var (
	DashboardKind             = reflect.TypeOf(Dashboard{}).Name()
	DashboardGroupKind        = schema.GroupKind{Group: Group, Kind: DashboardKind}.String()
	DashboardKindAPIVersion   = DashboardKind + "." + SchemeGroupVersion.String()
	DashboardGroupVersionKind = SchemeGroupVersion.WithKind(DashboardKind)
)
