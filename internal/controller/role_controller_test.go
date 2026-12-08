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

	centaurclient "github.com/WindKube/terraform-provider-centaur/pkg/client"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

const teamLabel = "team"

func newRole(ns, name, foreignID string) *centaurv1alpha1.Role {
	return &centaurv1alpha1.Role{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: centaurv1alpha1.RoleSpec{
			ManagedSpec: centaurv1alpha1.ManagedSpec{ConnectionRef: centaurv1alpha1.ConnectionReference{Name: connectionName}},
			ForeignID:   foreignID,
		},
	}
}

func roleReady(r *centaurv1alpha1.Role) func(Gomega) string {
	return readyReason(r, func() []metav1.Condition { return r.Status.Conditions })
}

// readyConnection creates a Ready Connection "centaur" with a 10s sync period.
func readyConnection(ns string) *centaurv1alpha1.Connection {
	Expect(k8sClient.Create(ctx, newAPIKeySecret(ns, centaurAPIKey))).To(Succeed())
	conn := newConnection(ns, centaurEndpoint)
	conn.Spec.SyncPeriod = &metav1.Duration{Duration: 10 * time.Second}
	Expect(k8sClient.Create(ctx, conn)).To(Succeed())
	Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonReconciled))
	return conn
}

func lookupRole(foreignID string) func(Gomega) *centaurclient.Role {
	return func(g Gomega) *centaurclient.Role {
		r, err := centaurAPI.LookupRole(ctx, foreignID)
		if centaurclient.IsNotFound(err) {
			return nil
		}
		g.Expect(err).NotTo(HaveOccurred())
		return r
	}
}

func gone(obj client.Object) func() bool {
	return func() bool { return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)) }
}

var _ = Describe("Role", func() {
	var ns string

	BeforeEach(func() {
		ns = newNamespace()
	})

	DescribeTable("rejects invalid specs",
		func(mutate func(*centaurv1alpha1.Role), msg string) {
			r := newRole(ns, "r", "ok")
			mutate(r)
			err := k8sClient.Create(ctx, r)
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "error: %v", err)
			Expect(err.Error()).To(ContainSubstring(msg))
		},
		Entry("infra", func(r *centaurv1alpha1.Role) { r.Spec.ForeignID = "infra" }, "reserved for Centaur"),
		Entry("infra-*", func(r *centaurv1alpha1.Role) { r.Spec.ForeignID = "infra-ops" }, "reserved for Centaur"),
		Entry("role OID", func(r *centaurv1alpha1.Role) { r.Spec.ForeignID = "role_01J" }, "must not start with role_"),
		Entry("bad characters", func(r *centaurv1alpha1.Role) { r.Spec.ForeignID = "a/b" }, "spec.foreignID"),
		Entry("empty foreignID", func(r *centaurv1alpha1.Role) { r.Spec.ForeignID = "" }, "spec.foreignID"),
		Entry("reserved label", func(r *centaurv1alpha1.Role) {
			r.Spec.Labels = map[string]string{skeleton.OwnerLabel: "x"}
		}, "reserved"),
		Entry("deletionPolicy", func(r *centaurv1alpha1.Role) { r.Spec.DeletionPolicy = "Keep" }, "spec.deletionPolicy"),
		Entry("adoptionPolicy", func(r *centaurv1alpha1.Role) { r.Spec.AdoptionPolicy = "Sometimes" }, "spec.adoptionPolicy"),
		Entry("no connectionRef", func(r *centaurv1alpha1.Role) { r.Spec.ConnectionRef.Name = "" }, "spec.connectionRef.name"),
	)

	It("keeps foreignID immutable", func() {
		r := newRole(ns, "r", "immutable")
		Expect(k8sClient.Create(ctx, r)).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(r), r)).To(Succeed())
			r.Spec.ForeignID = "changed"
			err := k8sClient.Update(ctx, r)
			g.Expect(apierrors.IsInvalid(err)).To(BeTrue(), "error: %v", err)
			g.Expect(err.Error()).To(ContainSubstring("foreignID is immutable"))
		}).Should(Succeed())
	})

	It("is ConnectionNotReady without a Connection", func() {
		r := newRole(ns, "r", randomID())
		Expect(k8sClient.Create(ctx, r)).To(Succeed())
		Eventually(roleReady(r)).Should(Equal(centaurv1alpha1.ReasonConnectionNotReady))
		Expect(r.Finalizers).To(ContainElement(centaurv1alpha1.Finalizer))
		Expect(k8sClient.Delete(ctx, r)).To(Succeed())
		Eventually(gone(r)).Should(BeTrue())
	})

	Context("against Centaur", func() {
		BeforeEach(func() {
			requireCentaur()
			readyConnection(ns)
		})

		It("creates, updates, corrects drift, recreates and deletes the role", func() {
			fid := randomID()
			r := newRole(ns, "r", fid)
			r.Spec.Name = "Operators"
			r.Spec.Labels = map[string]string{teamLabel: "a"}
			Expect(k8sClient.Create(ctx, r)).To(Succeed())
			Eventually(roleReady(r)).Should(Equal(centaurv1alpha1.ReasonReconciled))
			Expect(r.Status.ID).To(HavePrefix("role_"))
			Expect(r.Status.LastSyncTime).NotTo(BeNil())
			Eventually(eventReasons(r)).Should(ContainElement(skeleton.EventCreated))
			api := lookupRole(fid)(Default)
			Expect(api.ID).To(Equal(r.Status.ID))
			Expect(api.Name).To(Equal(new("Operators")))
			Expect(api.Labels).To(Equal(centaurclient.Labels{
				teamLabel: "a", skeleton.OwnerLabel: testOwnerID, skeleton.ResourceLabel: ns + "/r",
			}))

			By("updating the spec")
			r.Spec.Name = ""
			r.Spec.Labels = map[string]string{teamLabel: "b"}
			Expect(k8sClient.Update(ctx, r)).To(Succeed())
			Eventually(func(g Gomega) centaurclient.Labels { return lookupRole(fid)(g).Labels }).
				Should(HaveKeyWithValue(teamLabel, "b"))
			Expect(lookupRole(fid)(Default).Name).To(BeNil())
			Eventually(eventReasons(r)).Should(ContainElement(skeleton.EventUpdated))

			By("correcting drift made in Centaur")
			Eventually(roleReady(r)).Should(Equal(centaurv1alpha1.ReasonReconciled))
			_, err := centaurAPI.PutRole(ctx, r.Status.ID, centaurclient.RoleInput{ForeignID: fid, Name: new("edited")})
			Expect(err).NotTo(HaveOccurred())
			Eventually(func(g Gomega) *string { return lookupRole(fid)(g).Name }, 30*time.Second).Should(BeNil())
			Eventually(eventReasons(r)).Should(ContainElement(skeleton.EventDriftCorrected))

			By("recreating a role deleted in Centaur")
			oldID := r.Status.ID
			Expect(centaurAPI.DeleteRole(ctx, oldID)).To(Succeed())
			Eventually(func(g Gomega) string {
				g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(r), r)).To(Succeed())
				return r.Status.ID
			}, 30*time.Second).ShouldNot(Equal(oldID))
			Eventually(eventReasons(r)).Should(ContainElement(skeleton.EventRecreated))
			Expect(lookupRole(fid)(Default).ID).To(Equal(r.Status.ID))

			By("deleting the resource")
			Expect(k8sClient.Delete(ctx, r)).To(Succeed())
			Eventually(gone(r)).Should(BeTrue())
			Expect(lookupRole(fid)(Default)).To(BeNil())
		})

		It("leaves the role in Centaur with deletionPolicy Orphan", func() {
			fid := randomID()
			r := newRole(ns, "r", fid)
			r.Spec.DeletionPolicy = centaurv1alpha1.DeletionPolicyOrphan
			Expect(k8sClient.Create(ctx, r)).To(Succeed())
			Eventually(roleReady(r)).Should(Equal(centaurv1alpha1.ReasonReconciled))
			Expect(k8sClient.Delete(ctx, r)).To(Succeed())
			Eventually(gone(r)).Should(BeTrue())
			Expect(lookupRole(fid)(Default)).NotTo(BeNil())
			Expect(centaurAPI.DeleteRole(ctx, r.Status.ID)).To(Succeed())
		})

		It("refuses to adopt a role it doesn't own unless adoptionPolicy is Always", func() {
			fid := randomID()
			existing, err := centaurAPI.PutRole(ctx, fid, centaurclient.RoleInput{ForeignID: fid, Labels: centaurclient.Labels{"made": "console"}})
			Expect(err).NotTo(HaveOccurred())

			r := newRole(ns, "r", fid)
			Expect(k8sClient.Create(ctx, r)).To(Succeed())
			Eventually(roleReady(r)).Should(Equal(centaurv1alpha1.ReasonAlreadyExists))
			Eventually(eventReasons(r)).Should(ContainElement("AdoptionRefused"))
			Expect(r.Status.ID).To(BeEmpty())

			r.Spec.AdoptionPolicy = centaurv1alpha1.AdoptionPolicyAlways
			Expect(k8sClient.Update(ctx, r)).To(Succeed())
			Eventually(roleReady(r)).Should(Equal(centaurv1alpha1.ReasonReconciled))
			Expect(r.Status.ID).To(Equal(existing.ID))
			Eventually(eventReasons(r)).Should(ContainElement(skeleton.EventAdopted))
			Expect(lookupRole(fid)(Default).Labels).To(HaveKeyWithValue(skeleton.OwnerLabel, testOwnerID))
			Expect(lookupRole(fid)(Default).Labels).NotTo(HaveKey("made"))
		})

		It("re-adopts its own role after losing status and refuses a sibling's", func() {
			fid := randomID()
			_, err := centaurAPI.PutRole(ctx, fid, centaurclient.RoleInput{
				ForeignID: fid, Labels: skeleton.OwnerLabels(testOwnerID, ns, "mine"),
			})
			Expect(err).NotTo(HaveOccurred())

			sibling := newRole(ns, "sibling", fid)
			Expect(k8sClient.Create(ctx, sibling)).To(Succeed())
			Eventually(roleReady(sibling)).Should(Equal(centaurv1alpha1.ReasonConflict))

			mine := newRole(ns, "mine", fid)
			Expect(k8sClient.Create(ctx, mine)).To(Succeed())
			Eventually(roleReady(mine)).Should(Equal(centaurv1alpha1.ReasonReconciled))
			Eventually(eventReasons(mine)).Should(ContainElement(skeleton.EventAdopted))
		})

		It("holds the Connection's finalizer while a Role uses it", func() {
			r := newRole(ns, "r", randomID())
			Expect(k8sClient.Create(ctx, r)).To(Succeed())
			Eventually(roleReady(r)).Should(Equal(centaurv1alpha1.ReasonReconciled))

			conn := &centaurv1alpha1.Connection{}
			Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: ns, Name: connectionName}, conn)).To(Succeed())
			Expect(k8sClient.Delete(ctx, conn)).To(Succeed())
			Eventually(connReady(conn)).Should(Equal(centaurv1alpha1.ReasonDeletionBlocked))
			Expect(apimeta.FindStatusCondition(conn.Status.Conditions, centaurv1alpha1.ConditionReady).Message).To(ContainSubstring("Role/r"))

			Expect(k8sClient.Delete(ctx, r)).To(Succeed())
			Eventually(gone(r)).Should(BeTrue())
			Eventually(gone(conn)).Should(BeTrue())
		})
	})
})
