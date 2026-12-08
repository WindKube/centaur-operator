//go:build e2e

package e2e

import (
	"os/exec"
	"strings"

	. "github.com/onsi/gomega"

	"github.com/WindKube/centaur-operator/test/utils"
)

// kubectl runs kubectl in the test namespace and returns its trimmed output.
func kubectl(args ...string) (string, error) {
	return kubectlIn("", args...)
}

// kubectlIn runs kubectl in the test namespace with stdin.
func kubectlIn(stdin string, args ...string) (string, error) {
	cmd := exec.Command("kubectl", append([]string{"-n", testNamespace}, args...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := utils.Run(cmd)
	return strings.TrimSpace(out), err
}

func apply(manifest string) {
	_, err := kubectlIn(manifest, "apply", "-f", "-")
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
}

func jsonpath(g Gomega, resource, path string) string {
	out, err := kubectl("get", resource, "-o", "jsonpath="+path)
	g.Expect(err).NotTo(HaveOccurred())
	return out
}

// ready returns the Ready condition of resource as "Status/Reason".
func ready(g Gomega, resource string) string {
	return jsonpath(g, resource,
		`{.status.conditions[?(@.type=="Ready")].status}/{.status.conditions[?(@.type=="Ready")].reason}`)
}

// events lists the reasons of events of eventType about the object named name.
func events(g Gomega, name, eventType string) []string {
	out, err := kubectl("get", "events", "-o", "jsonpath={.items[*].reason}",
		"--field-selector", "involvedObject.name="+name+",type="+eventType)
	g.Expect(err).NotTo(HaveOccurred())
	return strings.Fields(out)
}
