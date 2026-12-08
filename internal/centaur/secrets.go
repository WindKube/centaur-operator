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
package centaur

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
)

// SecretLabel must be "true" on every Secret the operator reads. Without it,
// anyone allowed to create a Connection (or StaticSecret) could have the
// operator send any Secret in the namespace to an endpoint they control.
const SecretLabel = "centaur.windkube.com/secret"

// SecretNotFoundError means the Secret or its key is missing.
type SecretNotFoundError struct{ Msg string }

func (e *SecretNotFoundError) Error() string { return e.Msg }

// SecretNotAllowedError means the Secret lacks SecretLabel=true.
type SecretNotAllowedError struct{ Name string }

func (e *SecretNotAllowedError) Error() string {
	return fmt.Sprintf("Secret %q is not labelled %s=true; the operator only reads Secrets that opt in", e.Name, SecretLabel)
}

// EndpointNotAllowedError means the endpoint matches none of the operator's --allowed-endpoints.
type EndpointNotAllowedError struct {
	Endpoint string
	Allowed  []string
}

func (e *EndpointNotAllowedError) Error() string {
	return fmt.Sprintf("endpoint %q is not allowed by the operator (allowed: %s)", e.Endpoint, strings.Join(e.Allowed, ", "))
}

// SecretMetadata returns the metadata of an opted-in Secret from metadata, a
// reader backed by the metadata cache.
func SecretMetadata(ctx context.Context, metadata ctrlclient.Reader, key types.NamespacedName) (*metav1.PartialObjectMetadata, error) {
	m := &metav1.PartialObjectMetadata{}
	m.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))
	if err := metadata.Get(ctx, key, m); err != nil {
		return nil, secretErr(err, key.Name)
	}
	if m.Labels[SecretLabel] != "true" {
		return nil, &SecretNotAllowedError{Name: key.Name}
	}
	return m, nil
}

// ReadSecretKey reads key from an opted-in Secret through secrets, an uncached
// reader. It returns the value and the Secret's resourceVersion.
func ReadSecretKey(ctx context.Context, secrets ctrlclient.Reader, ref types.NamespacedName, key string) ([]byte, string, error) {
	s := &corev1.Secret{}
	if err := secrets.Get(ctx, ref, s); err != nil {
		return nil, "", secretErr(err, ref.Name)
	}
	if s.Labels[SecretLabel] != "true" {
		return nil, "", &SecretNotAllowedError{Name: ref.Name}
	}
	v, ok := s.Data[key]
	if !ok || len(v) == 0 {
		return nil, "", &SecretNotFoundError{Msg: fmt.Sprintf("Secret %q has no key %q", ref.Name, key)}
	}
	return v, s.ResourceVersion, nil
}

// EndpointAllowed reports whether endpoint equals or is under one of allowed;
// an empty list allows any endpoint.
func EndpointAllowed(endpoint string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	e := strings.TrimRight(endpoint, "/")
	for _, a := range allowed {
		a = strings.TrimRight(a, "/")
		if e == a || strings.HasPrefix(e, a+"/") {
			return true
		}
	}
	return false
}

func secretErr(err error, name string) error {
	if ctrlclient.IgnoreNotFound(err) == nil {
		return &SecretNotFoundError{Msg: fmt.Sprintf("Secret %q not found", name)}
	}
	return err
}
