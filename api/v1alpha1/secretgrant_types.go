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

// SecretGrantSpec grants static secrets to one grantee. It is not
// authoritative: it only manages the grants it created or adopted, and an
// identical existing grant is adopted unless adoptionPolicy is Never or IfOwned
// (grants carry no ownership labels, so IfOwned adopts nothing).
type SecretGrantSpec struct {
	ManagedSpec `json:",inline"`

	// grantee receives the secrets. Immutable.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="grantee is immutable"
	Grantee Grantee `json:"grantee"`

	// secrets granted to the grantee. Removing an entry deletes only that grant.
	// +required
	// +listType=atomic
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=256
	// +kubebuilder:validation:XValidation:rule="self.all(x, self.exists_one(y, y == x))",message="secrets entries must be unique"
	Secrets []GrantedSecret `json:"secrets"`
}

// Grantee is a role (a Role in this namespace or an existing Centaur role,
// including the api-rs-owned infra role) or a principal.
// +kubebuilder:validation:ExactlyOneOf=roleRef;role;principal
type Grantee struct {
	// roleRef names a Role in this namespace.
	// +optional
	RoleRef *LocalObjectReference `json:"roleRef,omitempty"`

	// role is an existing Centaur role.
	// +optional
	Role *RoleReference `json:"role,omitempty"`

	// principal is an existing Centaur principal. A principal that doesn't
	// exist yet is retried until Centaur creates it.
	// +optional
	Principal *PrincipalReference `json:"principal,omitempty"`
}

// GrantedSecret is a StaticSecret in this namespace or an existing Centaur static secret.
// +kubebuilder:validation:ExactlyOneOf=staticSecretRef;staticSecret
type GrantedSecret struct {
	// staticSecretRef names a StaticSecret in this namespace.
	// +optional
	StaticSecretRef *LocalObjectReference `json:"staticSecretRef,omitempty"`

	// staticSecret is an existing Centaur static secret.
	// +optional
	StaticSecret *StaticSecretReference `json:"staticSecret,omitempty"`
}

// SecretGrantStatus is the observed state of a SecretGrant.
type SecretGrantStatus struct {
	// id is the resolved grantee OID (role_... or prn_...).
	ManagedStatus `json:",inline"`

	// grantsReady is <ready>/<total> grants.
	// +optional
	GrantsReady string `json:"grantsReady,omitempty"`

	// grants are the grants this object manages, one per secrets entry.
	// +optional
	// +listType=map
	// +listMapKey=secret
	// +kubebuilder:validation:MaxItems=256
	Grants []GrantStatus `json:"grants,omitempty"`
}

// GrantStatus is the state of one secrets entry.
type GrantStatus struct {
	// secret identifies the secrets entry: staticSecretRef/<name>,
	// staticSecret.foreignID/<foreignID> or staticSecret.id/<id>.
	Secret string `json:"secret"`

	// secretID is the resolved secret OID.
	// +optional
	SecretID string `json:"secretID,omitempty"`

	// grantID is the grant OID, set while this object manages the grant.
	// +optional
	GrantID string `json:"grantID,omitempty"`

	// ready is true when the grant exists.
	Ready bool `json:"ready"`

	// message explains why the grant isn't ready.
	// +optional
	Message string `json:"message,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=cgrant,categories=centaur
// +kubebuilder:printcolumn:name="Grantee",type=string,JSONPath=".status.id"
// +kubebuilder:printcolumn:name="Grants",type=string,JSONPath=".status.grantsReady"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].status"
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].reason"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="Last-Sync",type=date,JSONPath=".status.lastSyncTime",priority=1
// +kubebuilder:printcolumn:name="Connection",type=string,JSONPath=".spec.connectionRef.name",priority=1

// SecretGrant grants static secrets to one Centaur role or principal.
type SecretGrant struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of SecretGrant
	// +required
	Spec SecretGrantSpec `json:"spec"`

	// status defines the observed state of SecretGrant
	// +optional
	Status SecretGrantStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// SecretGrantList contains a list of SecretGrant
type SecretGrantList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []SecretGrant `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &SecretGrant{}, &SecretGrantList{})
		return nil
	})
}

func (g *SecretGrant) GetConnectionName() string { return g.Spec.ConnectionRef.Name }

func (g *SecretGrant) Managed() (*ManagedSpec, *ManagedStatus) {
	return &g.Spec.ManagedSpec, &g.Status.ManagedStatus
}
