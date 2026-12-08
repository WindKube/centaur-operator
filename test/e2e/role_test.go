//go:build e2e

package e2e

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
)

func roleManifest(name, foreignID, displayName, extra string) string {
	return `apiVersion: centaur.windkube.com/v1alpha1
kind: Role
metadata:
  name: ` + name + `
spec:
  connectionRef:
    name: roles
  foreignID: ` + foreignID + `
  name: ` + displayName + `
  labels:
    team: e2e
` + extra
}

var _ = Describe("Role", Ordered, func() {
	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)

	var id string

	roleID := func(g Gomega, name string) string {
		return jsonpath(g, "roles.centaur.windkube.com/"+name, "{.status.id}")
	}

	BeforeAll(func() {
		apply(connectionManifest("roles", apiKeySecret))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "connection/roles")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
	})

	AfterAll(func(ctx context.Context) {
		_, _ = kubectl("delete", "roles.centaur.windkube.com", "e2e-role", "e2e-orphan", "e2e-foreign",
			"--ignore-not-found", "--timeout=1m")
		_, _ = kubectl("delete", "connection/roles", "--ignore-not-found", "--timeout=1m")
		for _, foreignID := range []string{"e2e-role", "e2e-orphan", "e2e-foreign"} {
			if r, err := centaur.LookupRole(ctx, foreignID); err == nil {
				_ = centaur.DeleteRole(ctx, r.ID)
			}
		}
	})

	It("creates the role in Centaur", func(ctx context.Context) {
		apply(roleManifest("e2e-role", "e2e-role", "E2E role", ""))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "roles.centaur.windkube.com/e2e-role")).To(Equal("True/Reconciled"))
			g.Expect(events(g, "e2e-role", "Normal")).To(ContainElement("Created"))
		}).Should(Succeed())

		id = roleID(Default, "e2e-role")
		Expect(id).To(HavePrefix("role_"))
		r, err := centaur.GetRole(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		Expect(r.ForeignID).To(HaveValue(Equal("e2e-role")))
		Expect(r.Name).To(HaveValue(Equal("E2E role")))
		Expect(r.Labels).To(HaveKeyWithValue("team", "e2e"))
		Expect(r.Labels).To(HaveKeyWithValue("k8s.windkube.com/resource", testNamespace+"/e2e-role"))
		Expect(r.Labels).To(HaveKey("k8s.windkube.com/owner"))
	})

	It("corrects drift made in Centaur", func(ctx context.Context) {
		r, err := centaur.GetRole(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		edited := "edited outside the operator"
		_, err = centaur.PutRole(ctx, id, client.RoleInput{ForeignID: "e2e-role", Name: &edited, Labels: r.Labels})
		Expect(err).NotTo(HaveOccurred())

		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-role", "Warning")).To(ContainElement("DriftCorrected"))
			r, err := centaur.GetRole(ctx, id)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(r.Name).To(HaveValue(Equal("E2E role")))
		}).Should(Succeed())
	})

	It("applies spec changes", func(ctx context.Context) {
		apply(roleManifest("e2e-role", "e2e-role", "E2E role v2", ""))
		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-role", "Normal")).To(ContainElement("Updated"))
			r, err := centaur.GetRole(ctx, id)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(r.Name).To(HaveValue(Equal("E2E role v2")))
		}).Should(Succeed())
	})

	It("recreates a role deleted in Centaur", func(ctx context.Context) {
		Expect(centaur.DeleteRole(ctx, id)).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-role", "Warning")).To(ContainElement("Recreated"))
			g.Expect(roleID(g, "e2e-role")).NotTo(Or(BeEmpty(), Equal(id)))
		}).Should(Succeed())
		id = roleID(Default, "e2e-role")
		_, err := centaur.GetRole(ctx, id)
		Expect(err).NotTo(HaveOccurred())
	})

	It("deletes the role in Centaur when deleted", func(ctx context.Context) {
		_, err := kubectl("delete", "roles.centaur.windkube.com/e2e-role", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		_, err = centaur.GetRole(ctx, id)
		Expect(client.IsNotFound(err)).To(BeTrue(), "GetRole(%s): %v", id, err)
	})

	It("leaves the role in Centaur with deletionPolicy Orphan", func(ctx context.Context) {
		apply(roleManifest("e2e-orphan", "e2e-orphan", "E2E orphan", "  deletionPolicy: Orphan\n"))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "roles.centaur.windkube.com/e2e-orphan")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
		orphanID := roleID(Default, "e2e-orphan")

		_, err := kubectl("delete", "roles.centaur.windkube.com/e2e-orphan", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-orphan", "Normal")).To(ContainElement("Orphaned"))
		}).Should(Succeed())
		_, err = centaur.GetRole(ctx, orphanID)
		Expect(err).NotTo(HaveOccurred())
	})

	It("does not adopt a role it does not own", func(ctx context.Context) {
		_, err := centaur.PutRole(ctx, "e2e-foreign", client.RoleInput{ForeignID: "e2e-foreign"})
		Expect(err).NotTo(HaveOccurred())
		apply(roleManifest("e2e-foreign", "e2e-foreign", "E2E foreign", ""))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "roles.centaur.windkube.com/e2e-foreign")).To(Equal("False/AlreadyExists"))
		}).Should(Succeed())
	})

	It("keeps its Connection until the role is deleted, and leaves the role it did not adopt", func(ctx context.Context) {
		_, err := kubectl("delete", "connection/roles", "--wait=false")
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "connection/roles")).To(Equal("False/DeletionBlocked"))
		}).Should(Succeed())

		_, err = kubectl("delete", "roles.centaur.windkube.com/e2e-foreign", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		_, err = centaur.LookupRole(ctx, "e2e-foreign")
		Expect(err).NotTo(HaveOccurred(), "the operator deleted a role it did not own")
		_, err = kubectl("wait", "--for=delete", "connection/roles", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
	})
})
