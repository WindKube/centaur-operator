//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/WindKube/centaur-operator/test/utils"
)

// installer puts the operator into the cluster. E2E_INSTALL picks one, so CI can run the suite once per method.
type installer struct {
	install   func()
	uninstall func()
}

var installers = map[string]installer{
	"kustomize": {install: installWithKustomize, uninstall: uninstallWithKustomize},
	"helm":      {install: installWithHelm, uninstall: uninstallWithHelm},
}

func selectedInstaller() installer {
	name := os.Getenv("E2E_INSTALL")
	if name == "" {
		name = "kustomize"
	}
	i, ok := installers[name]
	ExpectWithOffset(2, ok).To(BeTrue(), "unknown E2E_INSTALL %q", name)
	return i
}

func installOperator() {
	selectedInstaller().install()
}

func uninstallOperator() {
	selectedInstaller().uninstall()
}

func installWithKustomize() {
	By("creating manager namespace")
	_, err := utils.Run(exec.Command("kubectl", "create", "ns", namespace))
	Expect(err).NotTo(HaveOccurred(), "Failed to create namespace")

	By("labeling the namespace to enforce the restricted security policy")
	_, err = utils.Run(exec.Command("kubectl", "label", "--overwrite", "ns", namespace,
		"pod-security.kubernetes.io/enforce=restricted"))
	Expect(err).NotTo(HaveOccurred(), "Failed to label namespace with restricted policy")

	By("installing CRDs")
	_, err = utils.Run(exec.Command("task", "install"))
	Expect(err).NotTo(HaveOccurred(), "Failed to install CRDs")

	By("deploying the controller-manager")
	_, err = utils.Run(exec.Command("task", "deploy", fmt.Sprintf("IMG=%s", managerImage)))
	Expect(err).NotTo(HaveOccurred(), "Failed to deploy the controller-manager")
}

func uninstallWithKustomize() {
	By("undeploying the controller-manager")
	_, _ = utils.Run(exec.Command("task", "undeploy", "IGNORE_NOT_FOUND=true"))

	By("uninstalling CRDs")
	_, _ = utils.Run(exec.Command("task", "uninstall", "IGNORE_NOT_FOUND=true"))

	By("removing manager namespace")
	_, _ = utils.Run(exec.Command("kubectl", "delete", "ns", namespace, "--ignore-not-found"))
}

func installWithHelm() {
	By("creating manager namespace")
	_, err := utils.Run(exec.Command("kubectl", "create", "ns", namespace))
	Expect(err).NotTo(HaveOccurred(), "Failed to create namespace")

	By("labeling the namespace to enforce the restricted security policy")
	_, err = utils.Run(exec.Command("kubectl", "label", "--overwrite", "ns", namespace,
		"pod-security.kubernetes.io/enforce=restricted"))
	Expect(err).NotTo(HaveOccurred(), "Failed to label namespace with restricted policy")

	By("installing the chart")
	_, err = utils.Run(exec.Command("task", "helm:deploy", fmt.Sprintf("IMG=%s", managerImage),
		"HELM_NAMESPACE="+namespace, "HELM_ARGS=--set ownerID=e2e"))
	Expect(err).NotTo(HaveOccurred(), "Failed to install the chart")
}

func uninstallWithHelm() {
	By("uninstalling the chart")
	_, _ = utils.Run(exec.Command("task", "helm:uninstall", "HELM_NAMESPACE="+namespace))

	By("uninstalling CRDs kept by the chart")
	_, _ = utils.Run(exec.Command("task", "uninstall", "IGNORE_NOT_FOUND=true"))

	By("removing manager namespace")
	_, _ = utils.Run(exec.Command("kubectl", "delete", "ns", namespace, "--ignore-not-found"))
}
