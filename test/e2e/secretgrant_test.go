//go:build e2e

package e2e

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const secretGrantResource = "secretgrants.centaur.windkube.com/"

func secretGrantManifest(name, grantee, extra string) string {
	return `apiVersion: centaur.windkube.com/v1alpha1
kind: SecretGrant
metadata:
  name: ` + name + `
spec:
  connectionRef:
    name: grants
  grantee:
` + grantee + `  secrets:
    - staticSecretRef:
        name: e2e-granted
` + extra
}

var _ = Describe("SecretGrant", Ordered, func() {
	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(time.Second)

	var roleID, secretID, principalID string

	roleHasGrant := func(g Gomega, ctx context.Context) bool {
		grants, err := centaur.ListRoleGrants(ctx, roleID)
		g.Expect(err).NotTo(HaveOccurred())
		for _, gr := range grants {
			if gr.StaticSecretID != nil && *gr.StaticSecretID == secretID {
				return true
			}
		}
		return false
	}

	BeforeAll(func(ctx context.Context) {
		apply(connectionManifest("grants", apiKeySecret))
		apply(`apiVersion: centaur.windkube.com/v1alpha1
kind: Role
metadata:
  name: e2e-grantee
spec:
  connectionRef:
    name: grants
  foreignID: e2e-grantee
`)
		apply(`apiVersion: centaur.windkube.com/v1alpha1
kind: StaticSecret
metadata:
  name: e2e-granted
spec:
  connectionRef:
    name: grants
  foreignID: e2e-granted
  injectConfig:
    header: X-Token
  rules:
    - host: api.example.com
  source:
    env:
      var: E2E_TOKEN
`)
		Eventually(func(g Gomega) {
			g.Expect(ready(g, "roles.centaur.windkube.com/e2e-grantee")).To(Equal("True/Reconciled"))
			g.Expect(ready(g, staticSecretResource+"e2e-granted")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
		roleID = jsonpath(Default, "roles.centaur.windkube.com/e2e-grantee", "{.status.id}")
		secretID = jsonpath(Default, staticSecretResource+"e2e-granted", "{.status.id}")
		principalID = ensurePrincipal(ctx, "e2e-grant-principal").ID
	})

	AfterAll(func(ctx context.Context) {
		_, _ = kubectl("delete", "secretgrants.centaur.windkube.com", "--all", "--ignore-not-found", "--timeout=1m")
		_, _ = kubectl("delete", "roles.centaur.windkube.com/e2e-grantee", staticSecretResource+"e2e-granted",
			"--ignore-not-found", "--timeout=1m")
		_, _ = kubectl("delete", "connection/grants", "--ignore-not-found", "--timeout=1m")
		if grants, err := centaur.ListPrincipalGrants(ctx, principalID); err == nil {
			for _, gr := range grants {
				_ = centaur.DeleteGrant(ctx, gr.ID)
			}
		}
	})

	It("grants the secret to a role", func(ctx context.Context) {
		apply(secretGrantManifest("e2e-role-grant", "    roleRef:\n      name: e2e-grantee\n", ""))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, secretGrantResource+"e2e-role-grant")).To(Equal("True/Reconciled"))
			g.Expect(jsonpath(g, secretGrantResource+"e2e-role-grant", "{.status.grantsReady}")).To(Equal("1/1"))
			g.Expect(events(g, "e2e-role-grant", "Normal")).To(ContainElement("Created"))
		}).Should(Succeed())
		Expect(jsonpath(Default, secretGrantResource+"e2e-role-grant", "{.status.id}")).To(Equal(roleID))
		Eventually(roleHasGrant).WithArguments(ctx).Should(BeTrue())
	})

	It("regrants a grant deleted in Centaur", func(ctx context.Context) {
		grantID := jsonpath(Default, secretGrantResource+"e2e-role-grant", "{.status.grants[0].grantID}")
		Expect(grantID).NotTo(BeEmpty())
		Expect(centaur.DeleteGrant(ctx, grantID)).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(events(g, "e2e-role-grant", "Warning")).To(ContainElement("Recreated"))
			g.Expect(jsonpath(g, secretGrantResource+"e2e-role-grant", "{.status.grants[0].grantID}")).
				NotTo(Or(BeEmpty(), Equal(grantID)))
		}).Should(Succeed())
		Expect(roleHasGrant(Default, ctx)).To(BeTrue())
	})

	It("deletes the grant in Centaur when deleted", func(ctx context.Context) {
		_, err := kubectl("delete", secretGrantResource+"e2e-role-grant", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		Expect(roleHasGrant(Default, ctx)).To(BeFalse())
	})

	It("keeps a principal's grant with deletionPolicy Orphan", func(ctx context.Context) {
		apply(secretGrantManifest("e2e-principal-grant", "    principal:\n      foreignID: e2e-grant-principal\n",
			"  deletionPolicy: Orphan\n"))
		Eventually(func(g Gomega) {
			g.Expect(ready(g, secretGrantResource+"e2e-principal-grant")).To(Equal("True/Reconciled"))
		}).Should(Succeed())
		Expect(jsonpath(Default, secretGrantResource+"e2e-principal-grant", "{.status.id}")).To(Equal(principalID))

		_, err := kubectl("delete", secretGrantResource+"e2e-principal-grant", "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		grants, err := centaur.ListPrincipalGrants(ctx, principalID)
		Expect(err).NotTo(HaveOccurred())
		Expect(grants).To(ContainElement(HaveField("StaticSecretID", HaveValue(Equal(secretID)))))
	})
})
