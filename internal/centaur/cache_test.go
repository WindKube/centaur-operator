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
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

func TestClientCache(t *testing.T) {
	ctx := context.Background()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "key"},
		Data:       map[string][]byte{"api-key": []byte("k1")},
	}
	kube := fake.NewClientBuilder().WithObjects(secret).Build()
	cache := &ClientCache{Metadata: kube, Secrets: kube}
	conn := &centaurv1alpha1.Connection{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "c", Generation: 1},
		Spec: centaurv1alpha1.ConnectionSpec{
			Endpoint:        "https://console.example.com",
			APIKeySecretRef: centaurv1alpha1.SecretKeySelector{Name: "key", Key: "api-key"},
		},
	}

	c1, err := cache.Client(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if c2, _ := cache.Client(ctx, conn); c2 != c1 {
		t.Error("same generation and Secret: client was rebuilt")
	}
	limiter := cache.entries[types.NamespacedName{Namespace: "ns", Name: "c"}].limiter

	secret.Data["api-key"] = []byte("k2")
	if err := kube.Update(ctx, secret); err != nil {
		t.Fatal(err)
	}
	c3, _ := cache.Client(ctx, conn)
	if c3 == c1 {
		t.Error("Secret changed: client was not rebuilt")
	}
	if cache.entries[types.NamespacedName{Namespace: "ns", Name: "c"}].limiter != limiter {
		t.Error("rate limit unchanged: limiter was replaced")
	}

	conn.Generation = 2
	conn.Spec.RateLimit = &centaurv1alpha1.RateLimit{QPS: 1, Burst: 1}
	if c4, _ := cache.Client(ctx, conn); c4 == c3 {
		t.Error("generation changed: client was not rebuilt")
	}
	if cache.entries[types.NamespacedName{Namespace: "ns", Name: "c"}].limiter == limiter {
		t.Error("rate limit changed: limiter was kept")
	}

	conn.Spec.APIKeySecretRef.Key = "missing"
	conn.Generation = 3
	var notFound *SecretNotFoundError
	if _, err := cache.Client(ctx, conn); !errors.As(err, &notFound) {
		t.Errorf("missing key: got %v, want SecretNotFoundError", err)
	}
	conn.Spec.APIKeySecretRef.Name = "gone"
	if _, err := cache.Client(ctx, conn); !errors.As(err, &notFound) {
		t.Errorf("missing Secret: got %v, want SecretNotFoundError", err)
	}
}
