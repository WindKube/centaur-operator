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
	"strconv"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

func TestStaticSecretMatches(t *testing.T) {
	github := &centaurv1alpha1.StaticSecretSpec{
		ForeignID: "gh",
		Kind:      githubTokenKind,
		Source:    centaurv1alpha1.SecretSource{Env: &centaurv1alpha1.EnvSource{Var: githubTokenPlaceholder}},
	}
	stored := &client.StaticSecret{
		ID:            "ssr_1",
		Kind:          githubTokenKind,
		Labels:        client.Labels{"a": "1"},
		ReplaceConfig: &client.ReplaceConfig{ProxyValue: githubTokenPlaceholder, MatchHeaders: []string{authorizationHeader}, Require: new(false)},
		Source:        &client.SecretSource{SourceType: envSource, Config: map[string]any{"var": githubTokenPlaceholder}},
		Rules: []client.RequestRule{
			{Host: new("api.github.com"), HTTPMethods: []string{}, Paths: []string{}},
			{Host: new("github.com")},
			{Host: new("api.githubcopilot.com")},
		},
	}
	if !staticSecretMatches(staticSecretInput(github, map[string]string{"a": "1"}, nil), stored) {
		t.Error("github_token server defaults should match an omitted replaceConfig and rules")
	}

	withRequireUnset := *github
	withRequireUnset.ReplaceConfig = &centaurv1alpha1.ReplaceConfig{ProxyValue: githubTokenPlaceholder, MatchHeaders: []string{authorizationHeader}}
	if !staticSecretMatches(staticSecretInput(&withRequireUnset, map[string]string{"a": "1"}, nil), stored) {
		t.Error("an unset require should match the stored false for github_token")
	}

	for name, mutate := range map[string]func(*client.StaticSecret){
		"label":        func(s *client.StaticSecret) { s.Labels = client.Labels{"a": "2"} },
		"display name": func(s *client.StaticSecret) { s.Name = new("x") },
		"rule":         func(s *client.StaticSecret) { s.Rules = s.Rules[:2] },
		"source type": func(s *client.StaticSecret) {
			s.Source = &client.SecretSource{SourceType: "token_broker", Config: map[string]any{"var": githubTokenPlaceholder}}
		},
		"source key": func(s *client.StaticSecret) {
			s.Source = &client.SecretSource{SourceType: envSource, Config: map[string]any{"secret_ref": "OTHER"}}
		},
		"require": func(s *client.StaticSecret) {
			s.ReplaceConfig = &client.ReplaceConfig{ProxyValue: githubTokenPlaceholder, MatchHeaders: []string{authorizationHeader}, Require: new(true)}
		},
	} {
		drifted := *stored
		mutate(&drifted)
		if staticSecretMatches(staticSecretInput(github, map[string]string{"a": "1"}, nil), &drifted) {
			t.Errorf("drift in %s was not detected", name)
		}
	}
}

func TestSecretSourceConfig(t *testing.T) {
	src := secretSource(&centaurv1alpha1.SecretSource{
		AWSSSM:  &centaurv1alpha1.AWSSSMSource{Name: "/p", WithDecryption: new(true)},
		JSONKey: new("k"),
	}, nil)
	if src.SourceType != "aws_ssm" || src.Config["name"] != "/p" || src.Config["with_decryption"] != true || src.Config["json_key"] != "k" {
		t.Errorf("unexpected source %+v", src)
	}
	if _, ok := src.Config["region"]; ok {
		t.Error("unset region must not be sent")
	}
	if !sourceEqual(src, &client.SecretSource{SourceType: "aws_ssm", Config: map[string]any{"name": "/p", "with_decryption": strconv.FormatBool(true), "json_key": "k", "region": nil}}) {
		t.Error("stringified booleans and null keys should compare equal")
	}

	value := "v"
	cp := secretSource(&centaurv1alpha1.SecretSource{ControlPlane: &centaurv1alpha1.ControlPlaneSource{}}, &value)
	if cp.SourceType != "control_plane" || cp.Secret != &value || len(cp.Config) != 0 {
		t.Errorf("unexpected control_plane source %+v", cp)
	}
}
