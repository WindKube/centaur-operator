//go:build e2e

package e2e

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// samplePrincipal is the principal config/samples refer to.
const samplePrincipal = "slack-channel-C0123456789"

var _ = Describe("Samples", Ordered, func() {
	BeforeAll(func(ctx context.Context) {
		ensurePrincipal(ctx, samplePrincipal)
	})

	It("all become Ready", func() {
		_, err := kubectl("apply", "-k", "test/e2e/samples")
		Expect(err).NotTo(HaveOccurred())
		manifests, err := kubectl("kustomize", "test/e2e/samples")
		Expect(err).NotTo(HaveOccurred())
		_, err = kubectlIn(manifests, "wait", "--for=condition=Ready", "--timeout=2m", "-f", "-")
		Expect(err).NotTo(HaveOccurred())
	})

	It("are all removed when deleted", func() {
		_, err := kubectl("delete", "-k", "test/e2e/samples", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) {
			out, err := kubectl("get", "-k", "test/e2e/samples", "-o", "name", "--ignore-not-found")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(out).To(BeEmpty())
		}, time.Minute, time.Second).Should(Succeed())
	})
})
