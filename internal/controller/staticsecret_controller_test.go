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

	centaurclient "github.com/WindKube/terraform-provider-centaur/pkg/client"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

const valueKey = "token"

func newStaticSecret(ns, name string) *centaurv1alpha1.StaticSecret {
	return &centaurv1alpha1.StaticSecret{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: centaurv1alpha1.StaticSecretSpec{
			ManagedSpec:  connectionRef(),
			ForeignID:    randomID(),
			Name:         new("Envtest"),
			Labels:       map[string]string{"team": "platform"},
			InjectConfig: &centaurv1alpha1.InjectConfig{Header: new("X-Envtest"), Formatter: new("Bearer {{ .Value }}")},
			Source:       centaurv1alpha1.SecretSource{Env: &centaurv1alpha1.EnvSource{Var: "ENVTEST_TOKEN"}, TTL: new("5m")},
			Rules: []centaurv1alpha1.RequestRule{
				{Host: new("api.example.com"), HTTPMethods: []string{"GET"}, Paths: []string{"/v1"}},
				{CIDR: new("10.0.0.0/8")},
			},
		},
	}
}

func githubTokenSecret(ns, name string) *centaurv1alpha1.StaticSecret {
	return &centaurv1alpha1.StaticSecret{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: centaurv1alpha1.StaticSecretSpec{
			ManagedSpec: connectionRef(),
			ForeignID:   randomID(),
			Kind:        githubTokenKind,
			Source:      centaurv1alpha1.SecretSource{Env: &centaurv1alpha1.EnvSource{Var: githubTokenPlaceholder}},
			Rules:       []centaurv1alpha1.RequestRule{{Host: new("api.github.com")}, {Host: new("github.com")}},
		},
	}
}

func centaurSecret(obj *centaurv1alpha1.StaticSecret) func(Gomega) *centaurclient.StaticSecret {
	return func(g Gomega) *centaurclient.StaticSecret {
		g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
		g.Expect(obj.Status.ID).NotTo(BeEmpty())
		s, err := centaurAPI.GetStaticSecret(ctx, obj.Status.ID)
		g.Expect(err).NotTo(HaveOccurred())
		return s
	}
}

var _ = Describe("StaticSecret", func() {
	var ns string

	BeforeEach(func() {
		requireCentaur()
		ns = newNamespace()
		Expect(readyConnection(ns).Name).To(Equal(connectionName))
	})

	It("creates, updates, corrects drift and deletes the secret", func() {
		obj := newStaticSecret(ns, "custom")
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(obj.Status.ID).To(HavePrefix("ssr_"))
		Expect(obj.Finalizers).To(ContainElement(centaurv1alpha1.Finalizer))
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventCreated))

		s := centaurSecret(obj)(Default)
		Expect(s.Labels).To(Equal(centaurclient.Labels{
			"team": "platform", skeleton.OwnerLabel: testOwnerID, skeleton.ResourceLabel: ns + "/custom",
		}))
		Expect(*s.InjectConfig.Header).To(Equal("X-Envtest"))
		Expect(s.Source.SourceType).To(Equal(envSource))
		Expect(s.Source.Config).To(HaveKeyWithValue("ttl", "5m"))
		Expect(s.Rules).To(HaveLen(2))

		obj.Spec.Description = new("changed")
		Expect(k8sClient.Update(ctx, obj)).To(Succeed())
		Eventually(func(g Gomega) *string { return centaurSecret(obj)(g).Description }).Should(HaveValue(Equal("changed")))
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventUpdated))

		in := staticSecretInput(&obj.Spec, s.Labels, nil)
		in.Name = new("edited in the Console")
		_, err := centaurAPI.PutStaticSecret(ctx, obj.Status.ID, in)
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) *string { return centaurSecret(obj)(g).Name }).Should(HaveValue(Equal("Envtest")))
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventDriftCorrected))

		id := obj.Status.ID
		Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
		Eventually(gone(obj)).Should(BeTrue())
		_, err = centaurAPI.GetStaticSecret(ctx, id)
		Expect(centaurclient.IsNotFound(err)).To(BeTrue(), "error: %v", err)
	})

	It("keeps a github_token secret in sync with the server defaults", func() {
		obj := githubTokenSecret(ns, "github")
		obj.Spec.Rules = nil
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		s := centaurSecret(obj)(Default)
		Expect(s.ReplaceConfig.ProxyValue).To(Equal(githubTokenPlaceholder))
		Expect(s.Rules).To(HaveLen(3))

		first := obj.Status.LastSyncTime.Time
		Eventually(func(g Gomega) time.Time {
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
			return obj.Status.LastSyncTime.Time
		}, 30*time.Second).Should(BeTemporally(">", first))
		Expect(eventReasons(obj)(Default)).To(ConsistOf(skeleton.EventCreated))
	})

	It("pushes the controlPlane value when the Secret changes", func() {
		obj := newStaticSecret(ns, "control-plane")
		obj.Spec.Source = centaurv1alpha1.SecretSource{ControlPlane: &centaurv1alpha1.ControlPlaneSource{
			ValueFrom: centaurv1alpha1.ControlPlaneValueSource{
				SecretKeyRef: centaurv1alpha1.SecretKeySelector{Name: "value", Key: valueKey},
			},
		}}
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonSecretNotFound))

		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "value"},
			StringData: map[string]string{valueKey: "v1"},
		}
		Expect(k8sClient.Create(ctx, secret)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonSecretNotAllowed))
		Expect(obj.Status.ID).To(BeEmpty())

		secret.Labels = newAPIKeySecret(ns, "").Labels
		Expect(k8sClient.Update(ctx, secret)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(obj.Status.SourceSecretVersion).To(Equal(secret.ResourceVersion))
		Expect(centaurSecret(obj)(Default).Source.SourceType).To(Equal("control_plane"))
		version := obj.Status.SourceSecretVersion

		secret.StringData = map[string]string{valueKey: "v2"}
		Expect(k8sClient.Update(ctx, secret)).To(Succeed())
		Eventually(func(g Gomega) string {
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
			return obj.Status.SourceSecretVersion
		}).ShouldNot(Equal(version))
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventSecretValuePushed))
	})

	It("refuses to adopt an unowned secret until adoptionPolicy is Always", func() {
		obj := newStaticSecret(ns, "adopt")
		existing, err := centaurAPI.PutStaticSecret(ctx, obj.Spec.ForeignID,
			staticSecretInput(&obj.Spec, map[string]string{"made-by": "console"}, nil))
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonAlreadyExists))
		Eventually(eventReasons(obj)).Should(ContainElement("AdoptionRefused"))

		obj.Spec.AdoptionPolicy = centaurv1alpha1.AdoptionPolicyAlways
		obj.Spec.DeletionPolicy = centaurv1alpha1.DeletionPolicyOrphan
		Expect(k8sClient.Update(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(obj.Status.ID).To(Equal(existing.ID))
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventAdopted))
		Expect(centaurSecret(obj)(Default).Labels).To(HaveKeyWithValue(skeleton.OwnerLabel, testOwnerID))

		Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
		Eventually(gone(obj)).Should(BeTrue())
		_, err = centaurAPI.GetStaticSecret(ctx, existing.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(centaurAPI.DeleteStaticSecret(ctx, existing.ID)).To(Succeed())
	})

	It("recreates a secret deleted in Centaur", func() {
		obj := githubTokenSecret(ns, "recreate")
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		old := obj.Status.ID
		Expect(centaurAPI.DeleteStaticSecret(ctx, old)).To(Succeed())
		Eventually(func(g Gomega) string {
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
			return obj.Status.ID
		}).ShouldNot(Equal(old))
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventRecreated))
	})
})
