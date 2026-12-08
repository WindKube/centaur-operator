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

// ConditionReady is the only condition type: the Centaur object matches the spec as of status.lastSyncTime.
const ConditionReady = "Ready"

// Ready condition reasons. Every kind uses this fixed vocabulary.
const (
	ReasonReconciled         = "Reconciled"
	ReasonReconciling        = "Reconciling"
	ReasonConnectionNotReady = "ConnectionNotReady"
	ReasonReferenceNotFound  = "ReferenceNotFound"
	ReasonReferenceNotReady  = "ReferenceNotReady"
	ReasonPrincipalNotFound  = "PrincipalNotFound"
	ReasonSecretNotFound     = "SecretNotFound"
	ReasonSecretNotAllowed   = "SecretNotAllowed"
	ReasonEndpointNotAllowed = "EndpointNotAllowed"
	ReasonAlreadyExists      = "AlreadyExists"
	ReasonConflict           = "Conflict"
	ReasonInvalidSpec        = "InvalidSpec"
	ReasonUnauthorized       = "Unauthorized"
	ReasonAPIError           = "APIError"
	ReasonDeleting           = "Deleting"
	ReasonDeletionBlocked    = "DeletionBlocked"
)

// Finalizer is set on every object whose deletion needs the operator.
const Finalizer = "centaur.windkube.com/finalizer"

// SecretKeySelector selects a key of a Secret in the object's namespace.
type SecretKeySelector struct {
	// name of the Secret.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +required
	Name string `json:"name"`

	// key in the Secret's data.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	// +required
	Key string `json:"key"`
}
