/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package controller

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/WindKube/terraform-provider-centaur/pkg/centaurtest"
	centaurclient "github.com/WindKube/terraform-provider-centaur/pkg/client"
	corev1 "k8s.io/api/core/v1"
	eventsv1 "k8s.io/api/events/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/rand"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/centaur"
	"github.com/WindKube/centaur-operator/internal/skeleton"
	// +kubebuilder:scaffold:imports
)

const (
	testOwnerID    = "envtest"
	connectionName = "centaur"
)

var (
	ctx       context.Context
	cancel    context.CancelFunc
	testEnv   *envtest.Environment
	cfg       *rest.Config
	k8sClient client.Client

	// centaurEndpoint and centaurAPIKey are empty when no Console is available.
	centaurEndpoint string
	centaurAPIKey   string
	centaurStack    *centaurtest.Stack
	centaurAPI      *centaurclient.Client
)

func TestControllers(t *testing.T) {
	RegisterFailHandler(Fail)
	SetDefaultEventuallyTimeout(time.Minute)
	SetDefaultEventuallyPollingInterval(200 * time.Millisecond)

	RunSpecs(t, "Controller Suite")
}

var _ = BeforeSuite(func() {
	logf.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))

	ctx, cancel = context.WithCancel(context.TODO())

	Expect(centaurv1alpha1.AddToScheme(scheme.Scheme)).To(Succeed())

	// +kubebuilder:scaffold:scheme

	By("bootstrapping test environment")
	testEnv = &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}

	// Retrieve the first found binary directory to allow running tests from IDEs
	if getFirstFoundEnvTestBinaryDir() != "" {
		testEnv.BinaryAssetsDirectory = getFirstFoundEnvTestBinaryDir()
	}

	var err error
	cfg, err = testEnv.Start()
	Expect(err).NotTo(HaveOccurred())
	Expect(cfg).NotTo(BeNil())

	k8sClient, err = client.New(cfg, client.Options{Scheme: scheme.Scheme})
	Expect(err).NotTo(HaveOccurred())

	startCentaur()
	startManager()
})

var _ = AfterSuite(func() {
	By("tearing down the test environment")
	cancel()
	if centaurStack != nil {
		Expect(centaurStack.Terminate(context.Background())).To(Succeed())
	}
	Expect(testEnv.Stop()).To(Succeed())
})

// startCentaur uses CENTAUR_ENDPOINT/CENTAUR_API_KEY when set, otherwise starts a
// Console in Docker; without Docker the Centaur specs skip.
func startCentaur() {
	centaurEndpoint, centaurAPIKey = os.Getenv("CENTAUR_ENDPOINT"), os.Getenv("CENTAUR_API_KEY")
	if centaurEndpoint == "" {
		if exec.Command("docker", "info").Run() != nil {
			GinkgoWriter.Println("Docker is unavailable: skipping specs that need Centaur")
			return
		}
		By("starting a Centaur Console in Docker")
		startCtx, cancelStart := context.WithTimeout(ctx, 10*time.Minute)
		defer cancelStart()
		var err error
		centaurStack, err = centaurtest.Start(startCtx)
		Expect(err).NotTo(HaveOccurred())
		centaurEndpoint, centaurAPIKey = centaurStack.Endpoint, centaurStack.APIKey
	}
	var err error
	centaurAPI, err = centaurclient.New(centaurEndpoint, centaurAPIKey)
	Expect(err).NotTo(HaveOccurred())
}

func startManager() {
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:  scheme.Scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
	})
	Expect(err).NotTo(HaveOccurred())

	clients := &centaur.ClientCache{Metadata: mgr.GetClient(), Secrets: mgr.GetAPIReader()}
	recorder := mgr.GetEventRecorder("centaur-operator")
	Expect((&ConnectionReconciler{
		Client:     mgr.GetClient(),
		Clients:    clients,
		Recorder:   recorder,
		Dependents: Dependents(),
	}).SetupWithManager(mgr)).To(Succeed())
	Expect(SetupKinds(mgr, &skeleton.Config{
		Client:                mgr.GetClient(),
		Clients:               clients,
		Recorder:              recorder,
		OwnerID:               testOwnerID,
		DefaultDeletionPolicy: centaurv1alpha1.DeletionPolicyDelete,
	})).To(Succeed())

	go func() {
		defer GinkgoRecover()
		Expect(mgr.Start(ctx)).To(Succeed())
	}()
}

func requireCentaur() {
	if centaurEndpoint == "" {
		Skip("needs Centaur: Docker is unavailable and CENTAUR_ENDPOINT is unset")
	}
}

func randomID() string {
	return "envtest-" + rand.String(10)
}

func newNamespace() string {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "test-" + rand.String(8)}}
	Expect(k8sClient.Create(ctx, ns)).To(Succeed())
	return ns.Name
}

// readyReason returns the Ready condition's reason, or "" when it is unset or stale.
func readyReason(obj client.Object, conds func() []metav1.Condition) func(Gomega) string {
	return func(g Gomega) string {
		g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
		c := meta.FindStatusCondition(conds(), centaurv1alpha1.ConditionReady)
		if c == nil || c.ObservedGeneration != obj.GetGeneration() {
			return ""
		}
		return c.Reason
	}
}

// eventReasons lists the reasons of events regarding obj.
func eventReasons(obj client.Object) func(Gomega) []string {
	return func(g Gomega) []string {
		list := &eventsv1.EventList{}
		g.Expect(k8sClient.List(ctx, list, client.InNamespace(obj.GetNamespace()))).To(Succeed())
		var out []string
		for _, e := range list.Items {
			if e.Regarding.Name == obj.GetName() {
				out = append(out, e.Reason)
			}
		}
		return out
	}
}

// getFirstFoundEnvTestBinaryDir locates the first binary in the specified path.
// ENVTEST-based tests depend on specific binaries, usually located in paths set by
// controller-runtime. When running tests directly (e.g., via an IDE) without using
// Taskfile tasks, the 'BinaryAssetsDirectory' must be explicitly configured.
func getFirstFoundEnvTestBinaryDir() string {
	basePath := filepath.Join("..", "..", "bin", "k8s")
	entries, err := os.ReadDir(basePath)
	if err != nil {
		logf.Log.Error(err, "Failed to read directory", "path", basePath)
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return filepath.Join(basePath, entry.Name())
		}
	}
	return ""
}
