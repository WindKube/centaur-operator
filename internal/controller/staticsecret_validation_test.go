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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/rand"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

var _ = Describe("StaticSecret validation", func() {
	var ns string
	BeforeEach(func() { ns = newNamespace() })

	valid := func() centaurv1alpha1.StaticSecretSpec {
		return centaurv1alpha1.StaticSecretSpec{
			ManagedSpec:  connectionRef(),
			ForeignID:    randomID(),
			InjectConfig: &centaurv1alpha1.InjectConfig{Header: new("X-Token")},
			Source:       centaurv1alpha1.SecretSource{Env: &centaurv1alpha1.EnvSource{Var: "TOKEN"}},
			Rules:        []centaurv1alpha1.RequestRule{{Host: new("example.com")}},
		}
	}
	github := func() centaurv1alpha1.StaticSecretSpec {
		s := valid()
		s.Kind = githubTokenKind
		s.InjectConfig = nil
		s.Rules = nil
		return s
	}
	create := func(spec centaurv1alpha1.StaticSecretSpec) error {
		return k8sClient.Create(ctx, &centaurv1alpha1.StaticSecret{
			ObjectMeta: metav1.ObjectMeta{Name: "s-" + rand.String(6), Namespace: ns},
			Spec:       spec,
		})
	}

	DescribeTable("accepts",
		func(mutate func(*centaurv1alpha1.StaticSecretSpec), base func() centaurv1alpha1.StaticSecretSpec) {
			spec := base()
			mutate(&spec)
			Expect(create(spec)).To(Succeed())
		},
		Entry("a custom secret", func(*centaurv1alpha1.StaticSecretSpec) {}, valid),
		Entry("github_token with defaults", func(*centaurv1alpha1.StaticSecretSpec) {}, github),
		Entry("github_token with canonical replaceConfig and some hosts", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.ReplaceConfig = &centaurv1alpha1.ReplaceConfig{ProxyValue: githubTokenPlaceholder, MatchHeaders: []string{authorizationHeader}, Require: new(false)}
			s.Rules = []centaurv1alpha1.RequestRule{{Host: new("api.github.com")}, {Host: new("github.com")}}
		}, github),
		Entry("a controlPlane source", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Source = centaurv1alpha1.SecretSource{ControlPlane: &centaurv1alpha1.ControlPlaneSource{
				ValueFrom: centaurv1alpha1.ControlPlaneValueSource{SecretKeyRef: centaurv1alpha1.SecretKeySelector{Name: "s", Key: "k"}}}}
		}, valid),
		Entry("a cidr rule with methods and paths", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Rules = []centaurv1alpha1.RequestRule{{CIDR: new("10.0.0.0/8"), HTTPMethods: []string{"GET", "*"}, Paths: []string{"/v1"}}}
		}, valid),
	)

	DescribeTable("rejects",
		func(mutate func(*centaurv1alpha1.StaticSecretSpec), base func() centaurv1alpha1.StaticSecretSpec, msg string) {
			spec := base()
			mutate(&spec)
			err := create(spec)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(msg))
		},
		Entry("an infra- foreignID", func(s *centaurv1alpha1.StaticSecretSpec) { s.ForeignID = "infra-github" }, valid, "api-rs owns"),
		Entry("an ssr_ foreignID", func(s *centaurv1alpha1.StaticSecretSpec) { s.ForeignID = "ssr_x" }, valid, "OID prefix"),
		Entry("a foreignID with a slash", func(s *centaurv1alpha1.StaticSecretSpec) { s.ForeignID = "a/b" }, valid, "foreignID"),
		Entry("a reserved label", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Labels = map[string]string{"k8s.windkube.com/owner": "x"}
		}, valid, "reserved"),
		Entry("a custom secret without inject or replace", func(s *centaurv1alpha1.StaticSecretSpec) { s.InjectConfig = nil }, valid, "exactly one of injectConfig or replaceConfig"),
		Entry("a custom secret with both", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.ReplaceConfig = &centaurv1alpha1.ReplaceConfig{ProxyValue: "X"}
		}, valid, "exactly one of injectConfig or replaceConfig"),
		Entry("injectConfig with header and queryParam", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.InjectConfig.QueryParam = new("token")
		}, valid, "exactly one of"),
		Entry("a rule with host and cidr", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Rules[0].CIDR = new("10.0.0.0/8")
		}, valid, "exactly one of"),
		Entry("an unknown HTTP method", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Rules[0].HTTPMethods = []string{"FETCH"}
		}, valid, "Unsupported value"),
		Entry("a path without a leading slash", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Rules[0].Paths = []string{"v1"}
		}, valid, "should match '^/'"),
		Entry("two sources", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Source.TokenBroker = &centaurv1alpha1.TokenBrokerSource{CredentialID: "bcr_x"}
		}, valid, "exactly one of"),
		Entry("no source", func(s *centaurv1alpha1.StaticSecretSpec) { s.Source = centaurv1alpha1.SecretSource{} }, valid, "exactly one of"),
		Entry("ttl with controlPlane", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Source = centaurv1alpha1.SecretSource{TTL: new("5m"), ControlPlane: &centaurv1alpha1.ControlPlaneSource{
				ValueFrom: centaurv1alpha1.ControlPlaneValueSource{SecretKeyRef: centaurv1alpha1.SecretKeySelector{Name: "s", Key: "k"}}}}
		}, valid, "not allowed with controlPlane"),
		Entry("github_token with injectConfig", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.InjectConfig = &centaurv1alpha1.InjectConfig{Header: new(authorizationHeader)}
		}, github, "injectConfig is not allowed for github_token"),
		Entry("github_token with a non-canonical replaceConfig", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.ReplaceConfig = &centaurv1alpha1.ReplaceConfig{ProxyValue: githubTokenPlaceholder, MatchHeaders: []string{authorizationHeader}, MatchBody: new(false)}
		}, github, "github_token replaceConfig"),
		Entry("github_token with require true", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.ReplaceConfig = &centaurv1alpha1.ReplaceConfig{ProxyValue: githubTokenPlaceholder, MatchHeaders: []string{authorizationHeader}, Require: new(true)}
		}, github, "github_token replaceConfig"),
		Entry("github_token with a non-GitHub host", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Rules = []centaurv1alpha1.RequestRule{{Host: new("example.com")}}
		}, github, "github_token rules"),
		Entry("github_token with paths", func(s *centaurv1alpha1.StaticSecretSpec) {
			s.Rules = []centaurv1alpha1.RequestRule{{Host: new("github.com"), Paths: []string{"/x"}}}
		}, github, "github_token rules"),
	)

	It("rejects github_token with empty rules", func() {
		typed := &centaurv1alpha1.StaticSecret{
			TypeMeta:   metav1.TypeMeta{APIVersion: centaurv1alpha1.GroupVersion.String(), Kind: "StaticSecret"},
			ObjectMeta: metav1.ObjectMeta{Name: "empty-rules", Namespace: ns},
			Spec:       github(),
		}
		u, err := runtime.DefaultUnstructuredConverter.ToUnstructured(typed)
		Expect(err).NotTo(HaveOccurred())
		Expect(unstructured.SetNestedSlice(u, []any{}, "spec", "rules")).To(Succeed())
		obj := &unstructured.Unstructured{Object: u}
		err = k8sClient.Create(ctx, obj)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("github_token rules"))
	})

	It("keeps foreignID immutable", func() {
		obj := &centaurv1alpha1.StaticSecret{
			ObjectMeta: metav1.ObjectMeta{Name: "immutable", Namespace: ns},
			Spec:       valid(),
		}
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		obj.Spec.ForeignID = "changed-" + rand.String(6)
		err := k8sClient.Update(ctx, obj)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("foreignID is immutable"))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
	})
})
