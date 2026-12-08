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

// LocalObjectReference names an object in the same namespace.
type LocalObjectReference struct {
	// name of the object.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`
}

// RoleReference names an existing Centaur role, by foreignID or OID.
// +kubebuilder:validation:ExactlyOneOf=foreignID;id
type RoleReference struct {
	// foreignID of the role, for example infra.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ForeignID *string `json:"foreignID,omitempty"`

	// id is the role OID (role_...).
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^role_\S+$`
	ID *string `json:"id,omitempty"`
}

// PrincipalReference names an existing Centaur principal, by foreignID or OID.
// Principals are never created by the operator.
// +kubebuilder:validation:ExactlyOneOf=foreignID;id
type PrincipalReference struct {
	// foreignID of the principal, for example slack-channel-C0123.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ForeignID *string `json:"foreignID,omitempty"`

	// id is the principal OID (prn_...).
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^prn_\S+$`
	ID *string `json:"id,omitempty"`
}

// StaticSecretReference names an existing Centaur static secret, by foreignID or OID.
// +kubebuilder:validation:ExactlyOneOf=foreignID;id
type StaticSecretReference struct {
	// foreignID of the secret.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ForeignID *string `json:"foreignID,omitempty"`

	// id is the secret OID (ssr_...).
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^ssr_\S+$`
	ID *string `json:"id,omitempty"`
}
