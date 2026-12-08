//go:build e2e

package e2e

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"

	"github.com/WindKube/centaur-operator/test/utils"
)

const (
	centaurNamespace = "centaur"
	// testNamespace holds the operator's custom resources and a copy of the API key Secret.
	testNamespace   = "centaur-e2e"
	apiKeySecret    = "centaur-api-key"
	apiKeySecretKey = "api-key"
)

var (
	centaur        *client.Client
	centaurURL     string
	centaurAPIKey  string
	centaurForward *exec.Cmd
)

// setupCentaur deploys Centaur, mints an admin API key and opens a port-forward for the typed client.
func setupCentaur() {
	By("deploying Centaur and minting an admin API key")
	_, err := utils.Run(exec.Command("task", "centaur:up"))
	Expect(err).NotTo(HaveOccurred(), "Failed to deploy Centaur")

	out, err := utils.Run(exec.Command("kubectl", "-n", centaurNamespace, "get", "secret", apiKeySecret,
		"-o", "jsonpath={.data."+apiKeySecretKey+"}"))
	Expect(err).NotTo(HaveOccurred())
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out))
	Expect(err).NotTo(HaveOccurred())
	centaurAPIKey = string(key)

	By("port-forwarding to the Centaur API")
	centaurURL = forwardCentaurAPI()
	centaur, err = client.New(centaurURL, centaurAPIKey, client.WithUserAgent("centaur-operator-e2e"))
	Expect(err).NotTo(HaveOccurred())

	By("creating the test namespace with the API key Secret")
	_, err = utils.Run(exec.Command("kubectl", "create", "ns", testNamespace))
	Expect(err).NotTo(HaveOccurred())
	cmd := exec.Command("kubectl", "-n", testNamespace, "create", "secret", "generic", apiKeySecret,
		"--from-file="+apiKeySecretKey+"=/dev/stdin")
	cmd.Stdin = strings.NewReader(centaurAPIKey)
	_, err = utils.Run(cmd)
	Expect(err).NotTo(HaveOccurred())
	_, err = utils.Run(exec.Command("kubectl", "-n", testNamespace, "label", "secret", apiKeySecret,
		"centaur.windkube.com/secret=true"))
	Expect(err).NotTo(HaveOccurred())
}

func teardownCentaur() {
	_, _ = utils.Run(exec.Command("kubectl", "delete", "ns", testNamespace, "--ignore-not-found"))
	if centaurForward != nil && centaurForward.Process != nil {
		_ = centaurForward.Process.Kill()
		_ = centaurForward.Wait()
	}
}

// ensurePrincipal creates the principal foreignID unless it exists. pkg/client
// never creates principals (Centaur does on first use); a PUT by foreign ID does.
func ensurePrincipal(ctx context.Context, foreignID string) *client.Principal {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut,
		centaurURL+"/api/v1/principals/"+url.PathEscape(foreignID),
		strings.NewReader(`{"data":{"name":"`+foreignID+`"}}`))
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	req.Header.Set("Authorization", "Bearer "+centaurAPIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	_ = resp.Body.Close()
	ExpectWithOffset(1, resp.StatusCode).To(BeNumerically("<", 300))
	p, err := centaur.LookupPrincipal(ctx, foreignID)
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	return p
}

var forwardingFrom = regexp.MustCompile(`Forwarding from 127\.0\.0\.1:(\d+)`)

func forwardCentaurAPI() string {
	centaurForward = exec.Command("kubectl", "-n", centaurNamespace, "port-forward", "svc/api-rs", ":8080")
	stdout, err := centaurForward.StdoutPipe()
	Expect(err).NotTo(HaveOccurred())
	Expect(centaurForward.Start()).To(Succeed())

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if m := forwardingFrom.FindStringSubmatch(scanner.Text()); m != nil {
			go func() { _, _ = io.Copy(io.Discard, stdout) }()
			return "http://127.0.0.1:" + m[1]
		}
	}
	Fail("kubectl port-forward exited before forwarding to svc/api-rs")
	return ""
}

var _ = Describe("Centaur", func() {
	It("serves the bearer API with the minted key", func(ctx context.Context) {
		roles, err := centaur.ListRoles(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(roles).To(ContainElement(HaveField("ForeignID", HaveValue(Equal("infra")))))
	})
})
