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

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

func roleByForeignID(fid string) centaurv1alpha1.AssignedRole {
	return centaurv1alpha1.AssignedRole{Role: &centaurv1alpha1.RoleReference{ForeignID: new(fid)}}
}

func newRoleAssignment(ns, name string, principal centaurv1alpha1.PrincipalReference, roles ...centaurv1alpha1.AssignedRole) *centaurv1alpha1.RoleAssignment {
	return &centaurv1alpha1.RoleAssignment{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec:       centaurv1alpha1.RoleAssignmentSpec{ManagedSpec: connectionRef(), Principal: principal, Roles: roles},
	}
}

var _ = Describe("RoleAssignment", func() {
	var ns string

	BeforeEach(func() {
		requireCentaur()
		ns = newNamespace()
		Expect(readyConnection(ns).Name).To(Equal(connectionName))
	})

	It("assigns, adopts and unassigns only its roles", func() {
		p := createPrincipal(randomID())
		infra, err := centaurAPI.LookupRole(ctx, "infra")
		Expect(err).NotTo(HaveOccurred())
		Expect(principalRoles(p.ID)).To(ContainElement(infra.ID))
		r2 := createRole()
		Expect(centaurAPI.AssignRole(ctx, p.ID, r2.ID)).To(Succeed())
		role := newRole(ns, "assigned", randomID())
		Expect(k8sClient.Create(ctx, role)).To(Succeed())
		Eventually(roleReady(role)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		r1 := role.Status

		obj := newRoleAssignment(ns, "roles", centaurv1alpha1.PrincipalReference{ForeignID: p.ForeignID},
			centaurv1alpha1.AssignedRole{RoleRef: &centaurv1alpha1.LocalObjectReference{Name: role.Name}}, roleByForeignID("infra"))
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(obj.Status.ID).To(Equal(p.ID))
		Expect(obj.Status.RolesReady).To(Equal("2/2"))
		Expect(principalRoles(p.ID)).To(ConsistOf(infra.ID, r1.ID, r2.ID))
		Expect(eventReasons(obj)(Default)).To(ContainElements(skeleton.EventCreated, skeleton.EventAdopted))

		obj.Spec.Roles = obj.Spec.Roles[1:]
		Expect(k8sClient.Update(ctx, obj)).To(Succeed())
		Eventually(func() []string { return principalRoles(p.ID) }).Should(ConsistOf(infra.ID, r2.ID))

		Expect(centaurAPI.UnassignRole(ctx, p.ID, infra.ID)).To(Succeed())
		Eventually(eventReasons(obj)).Should(ContainElement(skeleton.EventRecreated))
		Eventually(func() []string { return principalRoles(p.ID) }).Should(ConsistOf(infra.ID, r2.ID))

		Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
		Eventually(gone(obj)).Should(BeTrue())
		Expect(principalRoles(p.ID)).To(ConsistOf(r2.ID))
	})

	It("rejects repeated entries and keeps the role of an aliased entry", func() {
		p := createPrincipal(randomID())
		role := newRole(ns, "aliased", randomID())
		Expect(k8sClient.Create(ctx, role)).To(Succeed())
		Eventually(roleReady(role)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		byRef := centaurv1alpha1.AssignedRole{RoleRef: &centaurv1alpha1.LocalObjectReference{Name: role.Name}}
		byID := centaurv1alpha1.AssignedRole{Role: &centaurv1alpha1.RoleReference{ID: new(role.Status.ID)}}
		principal := centaurv1alpha1.PrincipalReference{ID: new(p.ID)}

		err := k8sClient.Create(ctx, newRoleAssignment(ns, "repeated", principal, byRef, byRef))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("roles entries must be unique"))

		obj := newRoleAssignment(ns, "aliased", principal, byRef, byID)
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonInvalidSpec))
		Expect(obj.Status.RolesReady).To(Equal("1/2"))
		Expect(obj.Status.Assignments[0].Managed).To(BeTrue())
		Expect(obj.Status.Assignments[1].Managed).To(BeFalse())

		obj.Spec.Roles = obj.Spec.Roles[1:]
		Expect(k8sClient.Update(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(principalRoles(p.ID)).To(ContainElement(role.Status.ID))
		Expect(eventReasons(obj)(Default)).NotTo(ContainElement(skeleton.EventDeleted))
	})

	It("waits for a principal Centaur hasn't created yet, without creating it", func() {
		fid := randomID()
		r1 := createRole()
		obj := newRoleAssignment(ns, "later", centaurv1alpha1.PrincipalReference{ForeignID: new(fid)}, roleByForeignID(*r1.ForeignID))
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonPrincipalNotFound))
		Eventually(eventReasons(obj)).Should(ContainElement(centaurv1alpha1.ReasonPrincipalNotFound))
		_, err := centaurAPI.LookupPrincipal(ctx, fid)
		Expect(err).To(HaveOccurred())

		p := createPrincipal(fid)
		Eventually(ready(obj)).Should(Equal(centaurv1alpha1.ReasonReconciled))
		Expect(principalRoles(p.ID)).To(ContainElement(r1.ID))
	})

	It("reports Conflict when another RoleAssignment manages the same role", func() {
		p := createPrincipal(randomID())
		r1 := createRole()
		principal := centaurv1alpha1.PrincipalReference{ID: new(p.ID)}
		first := newRoleAssignment(ns, "first", principal, roleByForeignID(*r1.ForeignID))
		Expect(k8sClient.Create(ctx, first)).To(Succeed())
		Eventually(ready(first)).Should(Equal(centaurv1alpha1.ReasonReconciled))

		second := newRoleAssignment(ns, "second", principal, centaurv1alpha1.AssignedRole{Role: &centaurv1alpha1.RoleReference{ID: new(r1.ID)}})
		Expect(k8sClient.Create(ctx, second)).To(Succeed())
		Eventually(ready(second)).Should(Equal(centaurv1alpha1.ReasonConflict))

		Expect(k8sClient.Delete(ctx, second)).To(Succeed())
		Eventually(gone(second)).Should(BeTrue())
		Expect(principalRoles(p.ID)).To(ContainElement(r1.ID))
	})
})
