//go:build e2e

package e2e

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
)

const sandboxAccessResource = "principalsandboxaccesses.centaur.windkube.com/"

func sandboxAccessManifest(name, repoCache string) string {
	return `apiVersion: centaur.windkube.com/v1alpha1
kind: PrincipalSandboxAccess
metadata:
  name: ` + name + `
spec:
  connectionRef:
    name: sandbox-access
  principal:
    foreignID: e2e-sandbox
  repoCache: ` + repoCache + `
  sessionsReadEnabled: true
  workflowsReadEnabled: true
`
}

var _ = Describe("PrincipalSandboxAccess", Ordered, func() {
	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)

	var principalID string

	BeforeAll(func(ctx context.Context) {
		apply(connectionManifest("sandbox-access", apiKeySecret))
		principalID = ensurePrincipal(ctx, "e2e-sandbox").ID
	})

	AfterAll(func() {
		_, _ = kubectl("delete", "principalsandboxaccesses.centaur.windkube.com", "--all", "--ignore-not-found",
			"--timeout=1m")
		_, _ = kubectl("delete", "connection/sandbox-access", "--ignore-not-found", "--timeout=1m")
	})

	It("sets the principal's sandbox access", func(ctx context.Context) {
		apply(sandboxAccessManifest("e2e-access", "none"))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, sandboxAccessResource+"e2e-access")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
		Expect(jsonpath(Default, sandboxAccessResource+"e2e-access", "{.status.id}")).To(Equal(principalID))
		p, err := centaur.GetPrincipal(ctx, principalID)
		Expect(err).NotTo(HaveOccurred())
		Expect(p.SandboxRepoCache).To(Equal("none"))
		Expect(p.SandboxSessionsReadEnabled).To(BeTrue())
		Expect(p.SandboxWorkflowsReadEnabled).To(BeTrue())
	})

	It("corrects drift made in Centaur", func(ctx context.Context) {
		_, err := centaur.UpdatePrincipalSandboxAccess(ctx, principalID,
			client.SandboxAccess{WorkflowsReadEnabled: new(false)})
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-access", "Warning")).To(ContainElement("DriftCorrected"))
			p, err := centaur.GetPrincipal(ctx, principalID)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(p.SandboxWorkflowsReadEnabled).To(BeTrue())
		}).Should(Succeed())
	})

	It("reports a second object for the same principal as a Conflict and leaves Centaur alone",
		func(ctx context.Context) {
			apply(sandboxAccessManifest("e2e-access-twin", "public"))
			Eventually(func(g Gomega) {
				g.Expect(ready(g, sandboxAccessResource+"e2e-access-twin")).To(Equal("False/Conflict"))
			}).Should(Succeed())
			Expect(ready(Default, sandboxAccessResource+"e2e-access")).To(Equal("True/Reconciled"))
			Consistently(func(g Gomega) {
				p, err := centaur.GetPrincipal(ctx, principalID)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(p.SandboxRepoCache).To(Equal("none"))
			}, 15*time.Second, time.Second).Should(Succeed())
			_, err := kubectl("delete", sandboxAccessResource+"e2e-access-twin", "--timeout=1m")
			Expect(err).NotTo(HaveOccurred())
		})

	It("leaves the access in Centaur when deleted", func(ctx context.Context) {
		_, err := kubectl("delete", sandboxAccessResource+"e2e-access", "--timeout=1m")
		Expect(err).NotTo(HaveOccurred())
		p, err := centaur.GetPrincipal(ctx, principalID)
		Expect(err).NotTo(HaveOccurred())
		Expect(p.SandboxRepoCache).To(Equal("none"))
		Expect(p.SandboxWorkflowsReadEnabled).To(BeTrue())
	})
})
