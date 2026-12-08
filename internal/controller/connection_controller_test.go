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
package controller

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/centaur"
)

const apiKeyKey = "api-key"

func newConnection(ns, endpoint string) *centaurv1alpha1.Connection {
	return &centaurv1alpha1.Connection{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: connectionName},
		Spec: centaurv1alpha1.ConnectionSpec{
			Endpoint:        endpoint,
			APIKeySecretRef: centaurv1alpha1.SecretKeySelector{Name: "centaur-api-key", Key: apiKeyKey},
		},
	}
}

func newAPIKeySecret(ns, key string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: ns, Name: "centaur-api-key",
			Labels: map[string]string{centaur.SecretLabel: "true"},
		},
		StringData: map[string]string{apiKeyKey: key},
	}
}

func connReady(conn *centaurv1alpha1.Connection) func(Gomega) string {
	return readyReason(conn, func() []metav1.Condition { return conn.Status.Conditions })
}

var _ = Describe("Connection", func() {
	var ns string

	BeforeEach(func() {
		ns = newNamespace()
	})

	It("defaults syncPeriod and rateLimit", func() {
		conn := newConnection(ns, "https://console.example.com")
		Expect(k8sClient.Create(ctx, conn)).To(Succeed())
		Expect(conn.Spec.SyncPeriod.Duration).To(Equal(10 * time.Minute))
		Expect(*conn.Spec.RateLimit).To(Equal(centaurv1alpha1.RateLimit{QPS: 5, Burst: 10}))
	})

	DescribeTable("rejects invalid specs",
		func(mutate func(*centaurv1alpha1.ConnectionSpec), msg string) {
			conn := newConnection(ns, "https://console.example.com")
			mutate(&conn.Spec)
			err := k8sClient.Create(ctx, conn)
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "error: %v", err)
			Expect(err.Error()).To(ContainSubstring(msg))
		},
		Entry("non-http endpoint", func(s *centaurv1alpha1.ConnectionSpec) { s.Endpoint = "ftp://x" }, "spec.endpoint"),
		Entry("endpoint without host", func(s *centaurv1alpha1.ConnectionSpec) { s.Endpoint = "https://" }, "spec.endpoint"),
		Entry("short syncPeriod", func(s *centaurv1alpha1.ConnectionSpec) {
			s.SyncPeriod = &metav1.Duration{Duration: time.Second}
		}, "syncPeriod must be at least 10s"),
		Entry("zero qps", func(s *centaurv1alpha1.ConnectionSpec) {
			s.RateLimit = &centaurv1alpha1.RateLimit{QPS: -1, Burst: 1}
		}, "spec.rateLimit.qps"),
		Entry("empty secret key", func(s *centaurv1alpha1.ConnectionSpec) { s.APIKeySecretRef.Key = "" }, "spec.apiKeySecretRef.key"),
	)

	It("reports SecretNotFound until the API key Secret exists", func() {
		conn := newConnection(ns, "http://127.0.0.1:1")
		Expect(k8sClient.Create(ctx, conn)).To(Succeed())
		Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonSecretNotFound))
		Eventually(eventReasons(conn)).Should(ContainElement(centaurv1alpha1.ReasonSecretNotFound))
		Expect(conn.Finalizers).To(ContainElement(centaurv1alpha1.Finalizer))

		Expect(k8sClient.Create(ctx, newAPIKeySecret(ns, "key"))).To(Succeed())
		Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonAPIError))
	})

	It("refuses a Secret without the opt-in label", func() {
		secret := newAPIKeySecret(ns, "key")
		secret.Labels = nil
		Expect(k8sClient.Create(ctx, secret)).To(Succeed())
		conn := newConnection(ns, "http://127.0.0.1:1")
		Expect(k8sClient.Create(ctx, conn)).To(Succeed())
		Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonSecretNotAllowed))

		secret.Labels = map[string]string{centaur.SecretLabel: "true"}
		Expect(k8sClient.Update(ctx, secret)).To(Succeed())
		Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonAPIError))
	})

	It("removes its finalizer on delete when nothing uses it", func() {
		conn := newConnection(ns, "http://127.0.0.1:1")
		Expect(k8sClient.Create(ctx, conn)).To(Succeed())
		Eventually(func(g Gomega) []string {
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(conn), conn)).To(Succeed())
			return conn.Finalizers
		}).Should(ContainElement(centaurv1alpha1.Finalizer))
		Expect(k8sClient.Delete(ctx, conn)).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(conn), conn))
		}).Should(BeTrue())
	})

	Context("against Centaur", func() {
		BeforeEach(requireCentaur)

		It("is InvalidSpec when the endpoint isn't a Console", func() {
			Expect(k8sClient.Create(ctx, newAPIKeySecret(ns, centaurAPIKey))).To(Succeed())
			conn := newConnection(ns, centaurEndpoint+"/not-the-api")
			Expect(k8sClient.Create(ctx, conn)).To(Succeed())
			Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonInvalidSpec))
		})

		It("is Ready with a valid key and follows key rotation", func() {
			secret := newAPIKeySecret(ns, "not-a-key")
			Expect(k8sClient.Create(ctx, secret)).To(Succeed())
			conn := newConnection(ns, centaurEndpoint)
			Expect(k8sClient.Create(ctx, conn)).To(Succeed())
			Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonUnauthorized))
			Eventually(eventReasons(conn)).Should(ContainElement(centaurv1alpha1.ReasonUnauthorized))

			secret.StringData = map[string]string{apiKeyKey: centaurAPIKey}
			Expect(k8sClient.Update(ctx, secret)).To(Succeed())
			Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonReconciled))
			Expect(conn.Status.LastSyncTime).NotTo(BeNil())
			Expect(conn.Status.ObservedGeneration).To(Equal(conn.Generation))
		})
	})
})
