//go:build e2e

package e2e

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const centaurEndpoint = "http://api-rs.centaur.svc:8080"

// connectionManifest is a Connection named name reading key api-key from Secret secret.
func connectionManifest(name, secret string) string {
	return `apiVersion: centaur.windkube.com/v1alpha1
kind: Connection
metadata:
  name: ` + name + `
spec:
  endpoint: ` + centaurEndpoint + `
  syncPeriod: 10s
  apiKeySecretRef:
    name: ` + secret + `
    key: api-key
`
}

func secretManifest(name, apiKey string, optIn bool) string {
	label := ""
	if optIn {
		label = `  labels:
    centaur.windkube.com/secret: "true"
`
	}
	return `apiVersion: v1
kind: Secret
metadata:
  name: ` + name + `
` + label + `stringData:
  api-key: ` + apiKey + `
`
}

var _ = Describe("Connection", Ordered, func() {
	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)

	AfterAll(func() {
		_, _ = kubectl("delete", "connection/conn-good", "connection/conn-bad-key", "connection/conn-not-allowed",
			"--ignore-not-found")
		_, _ = kubectl("delete", "secret", "bad-key", "not-opted-in", "--ignore-not-found")
	})

	It("becomes Ready with the minted key", func() {
		apply(connectionManifest("conn-good", apiKeySecret))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "connection/conn-good")).To(Equal("True/Reconciled"))
			g.Expect(jsonpath(g, "connection/conn-good", "{.status.observedGeneration}")).
				To(Equal(jsonpath(g, "connection/conn-good", "{.metadata.generation}")))
			g.Expect(jsonpath(g, "connection/conn-good", "{.status.lastSyncTime}")).NotTo(BeEmpty())
		}).Should(Succeed())
	})

	It("reports a rejected API key as Unauthorized with a Warning event", func() {
		apply(secretManifest("bad-key", "iak_not_a_real_key", true))
		apply(connectionManifest("conn-bad-key", "bad-key"))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "connection/conn-bad-key")).To(Equal("False/Unauthorized"))
			g.Expect(events(g, "conn-bad-key", "Warning")).To(ContainElement("Unauthorized"))
		}).Should(Succeed())
	})

	It("refuses a Secret without the opt-in label", func() {
		apply(secretManifest("not-opted-in", centaurAPIKey, false))
		apply(connectionManifest("conn-not-allowed", "not-opted-in"))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "connection/conn-not-allowed")).To(Equal("False/SecretNotAllowed"))
		}).Should(Succeed())
	})

	It("is removed when deleted", func() {
		_, err := kubectl("delete", "connection/conn-good", "connection/conn-bad-key", "connection/conn-not-allowed",
			"--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		out, err := kubectl("get", "connections.centaur.windkube.com", "-o", "name")
		Expect(err).NotTo(HaveOccurred())
		Expect(out).NotTo(ContainSubstring("conn-"))
	})
})
