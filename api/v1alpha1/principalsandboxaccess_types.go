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

// PrincipalSandboxAccessSpec sets sandbox access fields on one principal. Only
// the fields that are set are written; the others are left as they are.
// Deleting the object always leaves the principal unchanged: the bearer API
// can't read the Console defaults, so there is nothing reliable to reset to.
// +kubebuilder:validation:AtLeastOneOf=repoCache;observabilityEnabled;sessionsReadEnabled;workflowsReadEnabled;workflowsWriteEnabled
type PrincipalSandboxAccessSpec struct {
	// connectionRef names the Connection in this namespace.
	// +required
	ConnectionRef ConnectionReference `json:"connectionRef"`

	// principal to configure. It is looked up, never created. Immutable.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="principal is immutable"
	Principal PrincipalReference `json:"principal"`

	// repoCache is the repository cache access in sandboxes.
	// +optional
	// +kubebuilder:validation:Enum=none;public;all
	RepoCache *string `json:"repoCache,omitempty"`

	// observabilityEnabled lets sandboxes read observability data.
	// +optional
	ObservabilityEnabled *bool `json:"observabilityEnabled,omitempty"`

	// sessionsReadEnabled lets sandboxes read sessions.
	// +optional
	SessionsReadEnabled *bool `json:"sessionsReadEnabled,omitempty"`

	// workflowsReadEnabled lets sandboxes read workflows.
	// +optional
	WorkflowsReadEnabled *bool `json:"workflowsReadEnabled,omitempty"`

	// workflowsWriteEnabled lets sandboxes write workflows.
	// +optional
	WorkflowsWriteEnabled *bool `json:"workflowsWriteEnabled,omitempty"`
}

// PrincipalSandboxAccessStatus is the observed state of a PrincipalSandboxAccess.
type PrincipalSandboxAccessStatus struct {
	// id is the resolved principal OID (prn_...).
	ManagedStatus `json:",inline"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=csba,categories=centaur
// +kubebuilder:printcolumn:name="Principal",type=string,JSONPath=".status.id"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].status"
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].reason"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="Last-Sync",type=date,JSONPath=".status.lastSyncTime",priority=1
// +kubebuilder:printcolumn:name="Connection",type=string,JSONPath=".spec.connectionRef.name",priority=1

// PrincipalSandboxAccess sets the sandbox access fields of one existing principal.
type PrincipalSandboxAccess struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of PrincipalSandboxAccess
	// +required
	Spec PrincipalSandboxAccessSpec `json:"spec"`

	// status defines the observed state of PrincipalSandboxAccess
	// +optional
	Status PrincipalSandboxAccessStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// PrincipalSandboxAccessList contains a list of PrincipalSandboxAccess
type PrincipalSandboxAccessList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []PrincipalSandboxAccess `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &PrincipalSandboxAccess{}, &PrincipalSandboxAccessList{})
		return nil
	})
}

func (p *PrincipalSandboxAccess) GetConnectionName() string { return p.Spec.ConnectionRef.Name }

// Managed returns a copy of the spec's connectionRef: the kind has no
// deletion or adoption policy.
func (p *PrincipalSandboxAccess) Managed() (*ManagedSpec, *ManagedStatus) {
	return &ManagedSpec{ConnectionRef: p.Spec.ConnectionRef}, &p.Status.ManagedStatus
}
