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

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// DeletionPolicy says what happens to the Centaur object when the resource is deleted.
// +kubebuilder:validation:Enum=Delete;Orphan
type DeletionPolicy string

const (
	DeletionPolicyDelete DeletionPolicy = "Delete"
	DeletionPolicyOrphan DeletionPolicy = "Orphan"
)

// AdoptionPolicy says whether an existing Centaur object may be taken over.
// +kubebuilder:validation:Enum=Never;IfOwned;Always
type AdoptionPolicy string

const (
	// AdoptionPolicyNever fails with AlreadyExists when the object exists.
	AdoptionPolicyNever AdoptionPolicy = "Never"
	// AdoptionPolicyIfOwned adopts only objects whose ownership labels name this operator and resource.
	AdoptionPolicyIfOwned AdoptionPolicy = "IfOwned"
	// AdoptionPolicyAlways adopts any existing object (import).
	AdoptionPolicyAlways AdoptionPolicy = "Always"
)

// ConnectionReference names a Connection in the resource's namespace.
type ConnectionReference struct {
	// name of the Connection.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +required
	Name string `json:"name"`
}

// ManagedSpec is embedded inline in the spec of every kind that manages a Centaur object.
type ManagedSpec struct {
	// connectionRef names the Connection used to reach Centaur.
	// +required
	ConnectionRef ConnectionReference `json:"connectionRef"`

	// deletionPolicy says whether deleting the resource deletes the Centaur object.
	// Defaults to the operator's --default-deletion-policy (Delete unless configured).
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`

	// adoptionPolicy says whether an existing Centaur object may be taken over on create.
	// The default depends on the kind.
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`
}

// ManagedStatus is embedded inline in the status of every kind that manages a Centaur object.
type ManagedStatus struct {
	// observedGeneration is the generation the status reflects.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// id is the Centaur object ID.
	// +optional
	ID string `json:"id,omitempty"`

	// lastSyncTime is the last time Centaur was read and found to match the spec.
	// +optional
	LastSyncTime *metav1.Time `json:"lastSyncTime,omitempty"`

	// conditions holds the Ready condition.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
