//go:build e2e

package e2e

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
)

const staticSecretResource = "staticsecrets.centaur.windkube.com/"

func staticSecretManifest(name, source string) string {
	return `apiVersion: centaur.windkube.com/v1alpha1
kind: StaticSecret
metadata:
  name: ` + name + `
spec:
  connectionRef:
    name: static-secrets
  foreignID: ` + name + `
  name: E2E static secret
  labels:
    team: e2e
  injectConfig:
    header: Authorization
    formatter: Bearer {{ .Value }}
  rules:
    - host: api.example.com
  source:
` + source
}

const envSource = `    env:
      var: E2E_TOKEN
`

func controlPlaneSource(secret string) string {
	return `    controlPlane:
      valueFrom:
        secretKeyRef:
          name: ` + secret + `
          key: api-key
`
}

var _ = Describe("StaticSecret", Ordered, func() {
	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)

	var id string

	staticSecretID := func(g Gomega, name string) string {
		return jsonpath(g, staticSecretResource+name, "{.status.id}")
	}

	BeforeAll(func() {
		apply(connectionManifest("static-secrets", apiKeySecret))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "connection/static-secrets")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
	})

	AfterAll(func(ctx context.Context) {
		_, _ = kubectl("delete", "staticsecrets.centaur.windkube.com", "--all", "--ignore-not-found", "--timeout=1m")
		_, _ = kubectl("delete", "connection/static-secrets", "--ignore-not-found", "--timeout=1m")
		_, _ = kubectl("delete", "secret", "e2e-value", "e2e-value-not-opted-in", "--ignore-not-found")
		for _, foreignID := range []string{"e2e-env", "e2e-pushed", "e2e-not-allowed"} {
			if s, err := centaur.LookupStaticSecret(ctx, foreignID); err == nil {
				_ = centaur.DeleteStaticSecret(ctx, s.ID)
			}
		}
	})

	It("creates the static secret in Centaur", func(ctx context.Context) {
		apply(staticSecretManifest("e2e-env", envSource))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, staticSecretResource+"e2e-env")).To(Equal("True/Reconciled"))
			g.Expect(events(g, "e2e-env", "Normal")).To(ContainElement("Created"))
		}).Should(Succeed())

		id = staticSecretID(Default, "e2e-env")
		Expect(id).To(HavePrefix("ssr_"))
		s, err := centaur.GetStaticSecret(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		Expect(s.ForeignID).To(HaveValue(Equal("e2e-env")))
		Expect(s.Name).To(HaveValue(Equal("E2E static secret")))
		Expect(s.Labels).To(HaveKeyWithValue("team", "e2e"))
		Expect(s.Labels).To(HaveKeyWithValue("k8s.windkube.com/resource", testNamespace+"/e2e-env"))
		Expect(s.InjectConfig).NotTo(BeNil())
		Expect(s.InjectConfig.Header).To(HaveValue(Equal("Authorization")))
		Expect(s.Rules).To(ConsistOf(HaveField("Host", HaveValue(Equal("api.example.com")))))
		Expect(s.Source).NotTo(BeNil())
		Expect(s.Source.SourceType).To(Equal("env"))
	})

	It("corrects drift made in Centaur", func(ctx context.Context) {
		s, err := centaur.GetStaticSecret(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		edited := "edited outside the operator"
		_, err = centaur.PutStaticSecret(ctx, id, client.StaticSecretInput{
			ForeignID: "e2e-env", Name: &edited, Description: s.Description, Labels: s.Labels, Kind: s.Kind,
			InjectConfig: s.InjectConfig, ReplaceConfig: s.ReplaceConfig, Source: s.Source, Rules: s.Rules,
		})
		Expect(err).NotTo(HaveOccurred())

		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-env", "Warning")).To(ContainElement("DriftCorrected"))
			s, err := centaur.GetStaticSecret(ctx, id)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(s.Name).To(HaveValue(Equal("E2E static secret")))
		}).Should(Succeed())
	})

	It("deletes the static secret in Centaur when deleted", func(ctx context.Context) {
		_, err := kubectl("delete", staticSecretResource+"e2e-env", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		_, err = centaur.GetStaticSecret(ctx, id)
		Expect(client.IsNotFound(err)).To(BeTrue(), "GetStaticSecret(%s): %v", id, err)
	})

	It("pushes a controlPlane value when its Secret changes", func(ctx context.Context) {
		apply(secretManifest("e2e-value", "first", true))
		apply(staticSecretManifest("e2e-pushed", controlPlaneSource("e2e-value")))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, staticSecretResource+"e2e-pushed")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
		version := jsonpath(Default, staticSecretResource+"e2e-pushed", "{.status.sourceSecretVersion}")
		Expect(version).NotTo(BeEmpty())
		s, err := centaur.GetStaticSecret(ctx, staticSecretID(Default, "e2e-pushed"))
		Expect(err).NotTo(HaveOccurred())
		Expect(s.Source).NotTo(BeNil())
		Expect(s.Source.SourceType).To(Equal("control_plane"))

		apply(secretManifest("e2e-value", "second", true))
		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-pushed", "Normal")).To(ContainElement("SecretValuePushed"))
			g.Expect(jsonpath(g, staticSecretResource+"e2e-pushed", "{.status.sourceSecretVersion}")).
				NotTo(Equal(version))
		}).Should(Succeed())
	})

	It("refuses a controlPlane Secret without the opt-in label", func() {
		apply(secretManifest("e2e-value-not-opted-in", "value", false))
		apply(staticSecretManifest("e2e-not-allowed", controlPlaneSource("e2e-value-not-opted-in")))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, staticSecretResource+"e2e-not-allowed")).To(Equal("False/SecretNotAllowed"))
		}).Should(Succeed())
	})
})
