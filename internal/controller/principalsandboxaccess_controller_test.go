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
	centaurclient "github.com/WindKube/terraform-provider-centaur/pkg/client"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

func newSandboxAccess(ns, name string, principal centaurv1alpha1.PrincipalReference) *centaurv1alpha1.PrincipalSandboxAccess {
	return &centaurv1alpha1.PrincipalSandboxAccess{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: centaurv1alpha1.PrincipalSandboxAccessSpec{
			ConnectionRef:        connectionRef().ConnectionRef,
			Principal:            principal,
			RepoCache:            new("public"),
			WorkflowsReadEnabled: new(true),
		},
	}
}

func principal(id string) func(Gomega) *centaurclient.Principal {
	return func(g Gomega) *centaurclient.Principal {
		p, err := centaurAPI.GetPrincipal(ctx, id)
		g.Expect(err).NotTo(HaveOccurred())
		return p
	}
}

var _ = Describe("PrincipalSandboxAccess", func() {
	var ns string

	BeforeEach(func() {
		requireCentaur()
		ns = newNamespace()
		Expect(readyConnection(ns).Name).To(Equal(connectionName))
	})

	It("writes only the set fields, corrects drift and orphans on delete", func() {
		p := createPrincipal(randomID())
		_, err := centaurAPI.UpdatePrincipalSandboxAccess(ctx, p.ID, centaurclient.SandboxAccess{SessionsReadEnabled: new(true)})
		Expect(err).NotTo(HaveOccurred())

		obj := newSandboxAccess(ns, "access", centaurv1alpha1.PrincipalReference{ForeignID: p.ForeignID})
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(obj.Status.ID).To(Equal(p.ID))
		Expect(obj.Finalizers).To(BeEmpty())
		got := principal(p.ID)(Default)
		Expect(got.SandboxRepoCache).To(Equal("public"))
		Expect(got.SandboxWorkflowsReadEnabled).To(BeTrue())
		Expect(got.SandboxSessionsReadEnabled).To(BeTrue())

		_, err = centaurAPI.UpdatePrincipalSandboxAccess(ctx, p.ID, centaurclient.SandboxAccess{RepoCache: new("none")})
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) string { return principal(p.ID)(g).SandboxRepoCache }).Should(Equal("public"))
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventDriftCorrected))

		Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
		Eventually(gone(obj)).Should(BeTrue())
		Expect(principal(p.ID)(Default).SandboxRepoCache).To(Equal("public"))
	})

	It("reports Conflict for a second object on the same principal", func() {
		p := createPrincipal(randomID())
		first := newSandboxAccess(ns, "first", centaurv1alpha1.PrincipalReference{ID: new(p.ID)})
		Expect(k8sClient.Create(ctx, first)).To(Succeed())
		Eventually(ready(first)).Should(Equal(centaurv1alpha1.ReasonReconciled))

		second := newSandboxAccess(ns, "second", centaurv1alpha1.PrincipalReference{ForeignID: p.ForeignID})
		second.Spec.RepoCache = new("all")
		Expect(k8sClient.Create(ctx, second)).To(Succeed())
		Eventually(ready(second)).Should(Equal(centaurv1alpha1.ReasonConflict))
		Expect(principal(p.ID)(Default).SandboxRepoCache).To(Equal("public"))
	})

	It("waits for a principal Centaur hasn't created yet", func() {
		fid := randomID()
		obj := newSandboxAccess(ns, "later", centaurv1alpha1.PrincipalReference{ForeignID: new(fid)})
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonPrincipalNotFound))
		p := createPrincipal(fid)
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(principal(p.ID)(Default).SandboxRepoCache).To(Equal("public"))
	})
})
