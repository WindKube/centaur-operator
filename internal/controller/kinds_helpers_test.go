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
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	centaurclient "github.com/WindKube/terraform-provider-centaur/pkg/client"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

func connectionRef() centaurv1alpha1.ManagedSpec {
	return centaurv1alpha1.ManagedSpec{ConnectionRef: centaurv1alpha1.ConnectionReference{Name: connectionName}}
}

// ready returns the Ready reason of a kind built on the skeleton.
func ready[T interface {
	client.Object
	Managed() (*centaurv1alpha1.ManagedSpec, *centaurv1alpha1.ManagedStatus)
}](obj T) func(Gomega) string {
	return readyReason(obj, func() []metav1.Condition {
		_, st := obj.Managed()
		return st.Conditions
	})
}

// createPrincipal creates a principal as Centaur would on first use. The bearer
// API can't delete principals, so it outlives the test.
func createPrincipal(foreignID string) *centaurclient.Principal {
	GinkgoHelper()
	body, err := json.Marshal(map[string]any{"data": map[string]any{"foreign_id": foreignID, "name": "envtest"}})
	Expect(err).NotTo(HaveOccurred())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(centaurEndpoint, "/")+"/api/v1/principals", bytes.NewReader(body))
	Expect(err).NotTo(HaveOccurred())
	req.Header.Set(authorizationHeader, "Bearer "+centaurAPIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	var out struct {
		Data centaurclient.Principal `json:"data"`
	}
	Expect(json.NewDecoder(resp.Body).Decode(&out)).To(Succeed())
	return &out.Data
}

// createSecret creates a static secret out of band and deletes it after the spec.
func createSecret() *centaurclient.StaticSecret {
	GinkgoHelper()
	obj := newStaticSecret("", "")
	s, err := centaurAPI.PutStaticSecret(ctx, obj.Spec.ForeignID, staticSecretInput(&obj.Spec, nil, nil))
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = centaurAPI.DeleteStaticSecret(ctx, s.ID) })
	return s
}

func roleGrants(roleID string) []string {
	GinkgoHelper()
	grants, err := centaurAPI.ListRoleGrants(ctx, roleID)
	Expect(err).NotTo(HaveOccurred())
	ids := make([]string, 0, len(grants))
	for _, g := range grants {
		ids = append(ids, g.SecretID())
	}
	return ids
}

func principalGrants(principalID string) []string {
	GinkgoHelper()
	grants, err := centaurAPI.ListPrincipalGrants(ctx, principalID)
	Expect(err).NotTo(HaveOccurred())
	ids := make([]string, 0, len(grants))
	for _, g := range grants {
		ids = append(ids, g.SecretID())
	}
	return ids
}

// createRole creates a role out of band and deletes it after the spec.
func createRole() *centaurclient.Role {
	GinkgoHelper()
	fid := randomID()
	r, err := centaurAPI.PutRole(ctx, fid, centaurclient.RoleInput{ForeignID: fid})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = centaurAPI.DeleteRole(ctx, r.ID) })
	return r
}

func principalRoles(principalID string) []string {
	GinkgoHelper()
	roles, err := centaurAPI.ListPrincipalRoles(ctx, principalID)
	Expect(err).NotTo(HaveOccurred())
	ids := make([]string, 0, len(roles))
	for _, r := range roles {
		ids = append(ids, r.ID)
	}
	return ids
}
