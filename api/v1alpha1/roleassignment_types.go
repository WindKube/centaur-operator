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

// RoleAssignmentSpec assigns roles to one principal. It is not authoritative:
// it only manages the assignments it made or adopted, and an existing
// assignment is adopted unless adoptionPolicy is Never or IfOwned.
type RoleAssignmentSpec struct {
	ManagedSpec `json:",inline"`

	// principal receives the roles. It is looked up, never created; a principal
	// that doesn't exist yet is retried until Centaur creates it. Immutable.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="principal is immutable"
	Principal PrincipalReference `json:"principal"`

	// roles assigned to the principal. Removing an entry unassigns only that role.
	// Unassigning the default infra role is permanent: defaults only apply when
	// a principal is created.
	// +required
	// +listType=atomic
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:XValidation:rule="self.all(x, self.exists_one(y, y == x))",message="roles entries must be unique"
	Roles []AssignedRole `json:"roles"`
}

// AssignedRole is a Role in this namespace or an existing Centaur role.
// +kubebuilder:validation:ExactlyOneOf=roleRef;role
type AssignedRole struct {
	// roleRef names a Role in this namespace.
	// +optional
	RoleRef *LocalObjectReference `json:"roleRef,omitempty"`

	// role is an existing Centaur role.
	// +optional
	Role *RoleReference `json:"role,omitempty"`
}

// RoleAssignmentStatus is the observed state of a RoleAssignment.
type RoleAssignmentStatus struct {
	// id is the resolved principal OID (prn_...).
	ManagedStatus `json:",inline"`

	// rolesReady is <ready>/<total> assignments.
	// +optional
	RolesReady string `json:"rolesReady,omitempty"`

	// assignments are the assignments this object manages, one per roles entry.
	// +optional
	// +listType=map
	// +listMapKey=role
	// +kubebuilder:validation:MaxItems=64
	Assignments []AssignmentStatus `json:"assignments,omitempty"`
}

// AssignmentStatus is the state of one roles entry.
type AssignmentStatus struct {
	// role identifies the roles entry: roleRef/<name>, role.foreignID/<foreignID> or role.id/<id>.
	Role string `json:"role"`

	// roleID is the resolved role OID.
	// +optional
	RoleID string `json:"roleID,omitempty"`

	// managed is true while this object manages the assignment.
	// +optional
	Managed bool `json:"managed,omitempty"`

	// ready is true when the principal holds the role.
	Ready bool `json:"ready"`

	// message explains why the assignment isn't ready.
	// +optional
	Message string `json:"message,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=cra,categories=centaur
// +kubebuilder:printcolumn:name="Principal",type=string,JSONPath=".status.id"
// +kubebuilder:printcolumn:name="Roles",type=string,JSONPath=".status.rolesReady"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].status"
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].reason"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="Last-Sync",type=date,JSONPath=".status.lastSyncTime",priority=1
// +kubebuilder:printcolumn:name="Connection",type=string,JSONPath=".spec.connectionRef.name",priority=1

// RoleAssignment assigns Centaur roles to one existing principal.
type RoleAssignment struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of RoleAssignment
	// +required
	Spec RoleAssignmentSpec `json:"spec"`

	// status defines the observed state of RoleAssignment
	// +optional
	Status RoleAssignmentStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// RoleAssignmentList contains a list of RoleAssignment
type RoleAssignmentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []RoleAssignment `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &RoleAssignment{}, &RoleAssignmentList{})
		return nil
	})
}

func (a *RoleAssignment) GetConnectionName() string { return a.Spec.ConnectionRef.Name }

func (a *RoleAssignment) Managed() (*ManagedSpec, *ManagedStatus) {
	return &a.Spec.ManagedSpec, &a.Status.ManagedStatus
}
