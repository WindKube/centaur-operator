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
package skeleton

import (
	"context"
	"maps"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

// Centaur labels the operator stamps on the objects it creates (kinds with labels only).
const (
	OwnerLabel    = "k8s.windkube.com/owner"
	ResourceLabel = "k8s.windkube.com/resource"
)

// +kubebuilder:rbac:groups="",resources=namespaces,resourceNames=kube-system,verbs=get

// ClusterOwnerID is the default --owner-id: the kube-system namespace UID, unique per cluster.
func ClusterOwnerID(ctx context.Context, r client.Reader) (string, error) {
	ns := &corev1.Namespace{}
	if err := r.Get(ctx, client.ObjectKey{Name: metav1.NamespaceSystem}, ns); err != nil {
		return "", err
	}
	return "cluster-" + string(ns.UID), nil
}

// OwnerLabels are the ownership labels for the resource namespace/name.
func OwnerLabels(ownerID, namespace, name string) map[string]string {
	return map[string]string{OwnerLabel: ownerID, ResourceLabel: namespace + "/" + name}
}

// WithOwnerLabels returns a copy of labels with owner merged in.
func WithOwnerLabels(labels, owner map[string]string) map[string]string {
	out := make(map[string]string, len(labels)+len(owner))
	maps.Copy(out, labels)
	maps.Copy(out, owner)
	return out
}

// StripOwnerLabels returns a copy of labels without the ownership labels.
func StripOwnerLabels(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels))
	for k, v := range labels {
		if k != OwnerLabel && k != ResourceLabel {
			out[k] = v
		}
	}
	return out
}

// CheckAdoption decides whether an existing Centaur object with labels may be
// adopted by the resource namespace/name. It returns nil, or a terminal
// AlreadyExists or Conflict error.
func CheckAdoption(policy centaurv1alpha1.AdoptionPolicy, labels map[string]string, ownerID, namespace, name, what string) error {
	resource := namespace + "/" + name
	switch {
	case policy == centaurv1alpha1.AdoptionPolicyAlways:
		return nil
	case policy == centaurv1alpha1.AdoptionPolicyIfOwned && labels[OwnerLabel] == ownerID && labels[ResourceLabel] == resource:
		return nil
	case policy == centaurv1alpha1.AdoptionPolicyIfOwned && labels[OwnerLabel] == ownerID:
		return Terminal(centaurv1alpha1.ReasonConflict, "%s already exists in Centaur and is managed by %s", what, labels[ResourceLabel])
	}
	hint := "set spec.adoptionPolicy: Always to adopt it"
	if owner := labels[OwnerLabel]; owner != "" {
		hint = "it is owned by operator " + owner + "; " + hint
	}
	return Terminal(centaurv1alpha1.ReasonAlreadyExists, "%s already exists in Centaur: %s", what, strings.TrimSpace(hint))
}
