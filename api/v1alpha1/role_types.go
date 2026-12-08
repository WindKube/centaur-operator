/*
Copyright 2026.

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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// RoleSpec defines the desired state of a Centaur role.
type RoleSpec struct {
	ManagedSpec `json:",inline"`

	// foreignID is the role's stable ID in Centaur. Immutable. infra and infra-*
	// belong to Centaur itself.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9._~-]+$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="foreignID is immutable"
	// +kubebuilder:validation:XValidation:rule="self != 'infra' && !self.startsWith('infra-')",message="foreignID infra and infra-* are reserved for Centaur"
	// +kubebuilder:validation:XValidation:rule="!self.startsWith('role_')",message="foreignID must not start with role_ (that is a Centaur role ID)"
	// +required
	ForeignID string `json:"foreignID"`

	// name is the display name.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	Name string `json:"name,omitempty"`

	// labels are the role's Centaur labels. The k8s.windkube.com/ prefix is reserved for ownership labels.
	// +kubebuilder:validation:MaxProperties=64
	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.startsWith('k8s.windkube.com/'))",message="label keys with the k8s.windkube.com/ prefix are reserved"
	// +optional
	Labels map[string]string `json:"labels,omitempty"`
}

// RoleStatus defines the observed state of Role.
type RoleStatus struct {
	ManagedStatus `json:",inline"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=crole,categories=centaur
// +kubebuilder:printcolumn:name="Foreign-ID",type=string,JSONPath=".spec.foreignID"
// +kubebuilder:printcolumn:name="ID",type=string,JSONPath=".status.id"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].status"
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].reason"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="Last-Sync",type=date,JSONPath=".status.lastSyncTime",priority=1
// +kubebuilder:printcolumn:name="Connection",type=string,JSONPath=".spec.connectionRef.name",priority=1

// Role is a Centaur role (role_...).
type Role struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of Role
	// +required
	Spec RoleSpec `json:"spec"`

	// status defines the observed state of Role
	// +optional
	Status RoleStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// RoleList contains a list of Role.
type RoleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []Role `json:"items"`
}

func (r *Role) GetConnectionName() string { return r.Spec.ConnectionRef.Name }

func (r *Role) Managed() (*ManagedSpec, *ManagedStatus) {
	return &r.Spec.ManagedSpec, &r.Status.ManagedStatus
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &Role{}, &RoleList{})
		return nil
	})
}
