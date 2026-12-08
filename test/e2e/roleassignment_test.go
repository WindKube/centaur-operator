//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const roleAssignmentResource = "roleassignments.centaur.windkube.com/"

func roleAssignmentManifest(name, principal string) string {
	return `apiVersion: centaur.windkube.com/v1alpha1
kind: RoleAssignment
metadata:
  name: ` + name + `
spec:
  connectionRef:
    name: assignments
  principal:
    foreignID: ` + principal + `
  roles:
    - roleRef:
        name: e2e-assigned
`
}

var _ = Describe("RoleAssignment", Ordered, func() {
	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)

	var roleID, principalID string

	holdsRole := func(g Gomega, ctx context.Context, principal string) bool {
		roles, err := centaur.ListPrincipalRoles(ctx, principal)
		g.Expect(err).NotTo(HaveOccurred())
		for _, r := range roles {
			if r.ID == roleID {
				return true
			}
		}
		return false
	}

	BeforeAll(func(ctx context.Context) {
		apply(connectionManifest("assignments", apiKeySecret))
		apply(`apiVersion: centaur.windkube.com/v1alpha1
kind: Role
metadata:
  name: e2e-assigned
spec:
  connectionRef:
    name: assignments
  foreignID: e2e-assigned
`)
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "roles.centaur.windkube.com/e2e-assigned")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
		roleID = jsonpath(Default, "roles.centaur.windkube.com/e2e-assigned", "{.status.id}")
		principalID = ensurePrincipal(ctx, "e2e-assignee").ID
	})

	AfterAll(func() {
		_, _ = kubectl("delete", "roleassignments.centaur.windkube.com", "--all", "--ignore-not-found", "--timeout=1m")
		_, _ = kubectl("delete", "roles.centaur.windkube.com/e2e-assigned", "--ignore-not-found", "--timeout=1m")
		_, _ = kubectl("delete", "connection/assignments", "--ignore-not-found", "--timeout=1m")
	})

	It("assigns the role to the principal", func(ctx context.Context) {
		apply(roleAssignmentManifest("e2e-assignment", "e2e-assignee"))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, roleAssignmentResource+"e2e-assignment")).To(Equal("True/Reconciled"))
			g.Expect(jsonpath(g, roleAssignmentResource+"e2e-assignment", "{.status.rolesReady}")).To(Equal("1/1"))
			g.Expect(events(g, "e2e-assignment", "Normal")).To(ContainElement("Created"))
		}).Should(Succeed())
		Expect(jsonpath(Default, roleAssignmentResource+"e2e-assignment", "{.status.id}")).To(Equal(principalID))
		Expect(holdsRole(Default, ctx, principalID)).To(BeTrue())
	})

	It("reassigns a role unassigned in Centaur", func(ctx context.Context) {
		Expect(centaur.UnassignRole(ctx, principalID, roleID)).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-assignment", "Warning")).To(ContainElement("Recreated"))
			g.Expect(holdsRole(g, ctx, principalID)).To(BeTrue())
		}).Should(Succeed())
	})

	It("unassigns the role when deleted", func(ctx context.Context) {
		_, err := kubectl("delete", roleAssignmentResource+"e2e-assignment", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		Expect(holdsRole(Default, ctx, principalID)).To(BeFalse())
	})

	It("waits for a principal that does not exist yet", func(ctx context.Context) {
		// Principals can't be deleted, so a rerun against the same Centaur needs a new one.
		principal := fmt.Sprintf("e2e-late-%d", GinkgoRandomSeed())
		apply(roleAssignmentManifest("e2e-late", principal))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, roleAssignmentResource+"e2e-late")).To(Equal("False/PrincipalNotFound"))
		}).Should(Succeed())

		late := ensurePrincipal(ctx, principal)
		Eventually(func(g Gomega) {
			g.Expect(ready(g, roleAssignmentResource+"e2e-late")).To(Equal("True/Reconciled"))
			g.Expect(holdsRole(g, ctx, late.ID)).To(BeTrue())
		}).Should(Succeed())
	})
})
