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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

func secretByID(id string) centaurv1alpha1.GrantedSecret {
	return centaurv1alpha1.GrantedSecret{StaticSecret: &centaurv1alpha1.StaticSecretReference{ID: new(id)}}
}

func newSecretGrant(ns, name string, grantee centaurv1alpha1.Grantee, secrets ...centaurv1alpha1.GrantedSecret) *centaurv1alpha1.SecretGrant {
	return &centaurv1alpha1.SecretGrant{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec:       centaurv1alpha1.SecretGrantSpec{ManagedSpec: connectionRef(), Grantee: grantee, Secrets: secrets},
	}
}

func grantStatus(obj *centaurv1alpha1.SecretGrant) func(Gomega) []centaurv1alpha1.GrantStatus {
	return func(g Gomega) []centaurv1alpha1.GrantStatus {
		g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
		return obj.Status.Grants
	}
}

var _ = Describe("SecretGrant", func() {
	var ns string

	BeforeEach(func() {
		requireCentaur()
		ns = newNamespace()
		Expect(readyConnection(ns).Name).To(Equal(connectionName))
	})

	It("grants a GitHub token to the infra role", func() {
		token := githubTokenSecret(ns, "github-token")
		Expect(k8sClient.Create(ctx, token)).To(Succeed())
		Eventually(ready(token)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		s := centaurSecret(token)(Default)
		Expect(s.Kind).To(Equal(githubTokenKind))
		Expect(s.Rules).To(HaveLen(2))

		infra, err := centaurAPI.LookupRole(ctx, "infra")
		Expect(err).NotTo(HaveOccurred())
		grant := newSecretGrant(ns, "infra",
			centaurv1alpha1.Grantee{Role: &centaurv1alpha1.RoleReference{ForeignID: new("infra")}},
			centaurv1alpha1.GrantedSecret{StaticSecretRef: &centaurv1alpha1.LocalObjectReference{Name: "github-token"}})
		Expect(k8sClient.Create(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(grant.Status.ID).To(Equal(infra.ID))
		Expect(grant.Status.GrantsReady).To(Equal("1/1"))
		Expect(grant.Status.Grants[0].GrantID).To(HavePrefix("grant_"))
		Expect(roleGrants(infra.ID)).To(ContainElement(token.Status.ID))

		Expect(k8sClient.Delete(ctx, grant)).To(Succeed())
		Eventually(gone(grant)).Should(BeTrue())
		Expect(roleGrants(infra.ID)).NotTo(ContainElement(token.Status.ID))
	})

	It("follows a Role and StaticSecret by reference, including a recreated Role", func() {
		role := newRole(ns, "grantee", randomID())
		Expect(k8sClient.Create(ctx, role)).To(Succeed())
		secret := newStaticSecret(ns, "token")
		Expect(k8sClient.Create(ctx, secret)).To(Succeed())
		grant := newSecretGrant(ns, "by-reference",
			centaurv1alpha1.Grantee{RoleRef: &centaurv1alpha1.LocalObjectReference{Name: role.Name}},
			centaurv1alpha1.GrantedSecret{StaticSecretRef: &centaurv1alpha1.LocalObjectReference{Name: "token"}})
		Expect(k8sClient.Create(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Eventually(roleReady(role)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Eventually(ready(secret)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(grant.Status.ID).To(Equal(role.Status.ID))
		Expect(roleGrants(role.Status.ID)).To(ConsistOf(secret.Status.ID))

		oldRole := role.Status.ID
		Expect(k8sClient.Delete(ctx, role)).To(Succeed())
		Eventually(gone(role)).Should(BeTrue())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReferenceNotFound))

		role = newRole(ns, role.Name, randomID())
		Expect(k8sClient.Create(ctx, role)).To(Succeed())
		Eventually(roleReady(role)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(role.Status.ID).NotTo(Equal(oldRole))
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(grant.Status.ID).To(Equal(role.Status.ID))
		Expect(roleGrants(role.Status.ID)).To(ConsistOf(secret.Status.ID))
	})

	It("rejects repeated entries and keeps the grant of an aliased entry", func() {
		p := createPrincipal(randomID())
		secret := newStaticSecret(ns, "aliased")
		Expect(k8sClient.Create(ctx, secret)).To(Succeed())
		Eventually(ready(secret)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		byRef := centaurv1alpha1.GrantedSecret{StaticSecretRef: &centaurv1alpha1.LocalObjectReference{Name: secret.Name}}
		grantee := centaurv1alpha1.Grantee{Principal: &centaurv1alpha1.PrincipalReference{ID: new(p.ID)}}

		err := k8sClient.Create(ctx, newSecretGrant(ns, "repeated", grantee, byRef, byRef))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("secrets entries must be unique"))

		grant := newSecretGrant(ns, "aliased", grantee, byRef, secretByID(secret.Status.ID))
		Expect(k8sClient.Create(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonInvalidSpec))
		Expect(grant.Status.GrantsReady).To(Equal("1/2"))
		grantID := grant.Status.Grants[0].GrantID
		Expect(grantID).To(HavePrefix("grant_"))
		Expect(grant.Status.Grants[1].GrantID).To(BeEmpty())

		grant.Spec.Secrets = grant.Spec.Secrets[1:]
		Expect(k8sClient.Update(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(principalGrants(p.ID)).To(ConsistOf(secret.Status.ID))
		Expect(grant.Status.Grants).To(HaveLen(1))
		Expect(grant.Status.Grants[0].GrantID).To(Equal(grantID))

		grant.Spec.Secrets = []centaurv1alpha1.GrantedSecret{byRef, secretByID(secret.Status.ID)}
		Expect(k8sClient.Update(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonInvalidSpec))
		grant.Spec.Secrets = []centaurv1alpha1.GrantedSecret{byRef}
		Expect(k8sClient.Update(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(principalGrants(p.ID)).To(ConsistOf(secret.Status.ID))
	})

	It("manages only its own entries on a principal", func() {
		p := createPrincipal(randomID())
		a, b, c := createSecret(), createSecret(), createSecret()
		consoleGrant, err := centaurAPI.GrantToPrincipal(ctx, p.ID, c.ID)
		Expect(err).NotTo(HaveOccurred())
		unmanaged, err := centaurAPI.GrantToPrincipal(ctx, p.ID, b.ID)
		Expect(err).NotTo(HaveOccurred())
		_ = unmanaged

		grant := newSecretGrant(ns, "principal",
			centaurv1alpha1.Grantee{Principal: &centaurv1alpha1.PrincipalReference{ForeignID: p.ForeignID}},
			secretByID(a.ID), secretByID(c.ID))
		Expect(k8sClient.Create(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(grant.Status.GrantsReady).To(Equal("2/2"))
		Expect(grant.Status.Grants[1].GrantID).To(Equal(consoleGrant.ID))
		Expect(eventReasons(grant)(Default)).To(ContainElements(skeleton.EventCreated, skeleton.EventAdopted))

		grant.Spec.Secrets = grant.Spec.Secrets[1:]
		Expect(k8sClient.Update(ctx, grant)).To(Succeed())
		Eventually(func() []string { return principalGrants(p.ID) }).Should(ConsistOf(b.ID, c.ID))
		Eventually(grantStatus(grant)).Should(HaveLen(1))

		Expect(centaurAPI.DeleteGrant(ctx, grant.Status.Grants[0].GrantID)).To(Succeed())
		Eventually(eventReasons(grant)).Should(ContainElement(skeleton.EventRecreated))
		Eventually(func() []string { return principalGrants(p.ID) }).Should(ConsistOf(b.ID, c.ID))

		Expect(k8sClient.Delete(ctx, grant)).To(Succeed())
		Eventually(gone(grant)).Should(BeTrue())
		Expect(principalGrants(p.ID)).To(ConsistOf(b.ID))
	})

	It("refuses an existing grant with adoptionPolicy Never", func() {
		p := createPrincipal(randomID())
		a := createSecret()
		_, err := centaurAPI.GrantToPrincipal(ctx, p.ID, a.ID)
		Expect(err).NotTo(HaveOccurred())
		grant := newSecretGrant(ns, "never",
			centaurv1alpha1.Grantee{Principal: &centaurv1alpha1.PrincipalReference{ID: new(p.ID)}}, secretByID(a.ID))
		grant.Spec.AdoptionPolicy = centaurv1alpha1.AdoptionPolicyNever
		Expect(k8sClient.Create(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonAlreadyExists))
		Expect(grant.Status.GrantsReady).To(Equal("0/1"))

		Expect(k8sClient.Delete(ctx, grant)).To(Succeed())
		Eventually(gone(grant)).Should(BeTrue())
		Expect(principalGrants(p.ID)).To(ConsistOf(a.ID))
	})

	It("reports Conflict when another SecretGrant manages the same grant", func() {
		p := createPrincipal(randomID())
		a := createSecret()
		grantee := centaurv1alpha1.Grantee{Principal: &centaurv1alpha1.PrincipalReference{ID: new(p.ID)}}
		first := newSecretGrant(ns, "first", grantee, secretByID(a.ID))
		Expect(k8sClient.Create(ctx, first)).To(Succeed())
		Eventually(ready(first)).Should(Equal(centaurv1alpha1.ReasonReconciled))

		other := newNamespace()
		readyConnection(other)
		second := newSecretGrant(other, "second", grantee, secretByID(a.ID))
		Expect(k8sClient.Create(ctx, second)).To(Succeed())
		Eventually(ready(second)).Should(Equal(centaurv1alpha1.ReasonConflict))
		Expect(second.Status.Grants[0].GrantID).To(BeEmpty())

		Expect(k8sClient.Delete(ctx, second)).To(Succeed())
		Eventually(gone(second)).Should(BeTrue())
		Expect(principalGrants(p.ID)).To(ConsistOf(a.ID))
		Expect(ready(first)(Default)).To(Equal(centaurv1alpha1.ReasonReconciled))
	})

	It("waits for a principal Centaur hasn't created yet", func() {
		fid := randomID()
		a := createSecret()
		grant := newSecretGrant(ns, "later",
			centaurv1alpha1.Grantee{Principal: &centaurv1alpha1.PrincipalReference{ForeignID: new(fid)}}, secretByID(a.ID))
		Expect(k8sClient.Create(ctx, grant)).To(Succeed())
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonPrincipalNotFound))

		p := createPrincipal(fid)
		Eventually(ready(grant)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(principalGrants(p.ID)).To(ConsistOf(a.ID))
	})
})
