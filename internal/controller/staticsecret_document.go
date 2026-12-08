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
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

const (
	githubTokenKind        = "github_token"
	githubTokenPlaceholder = "GITHUB_TOKEN"
	authorizationHeader    = "Authorization"
	envSource              = "env"
)

var githubTokenHosts = []string{"api.github.com", "github.com", "api.githubcopilot.com"}

// staticSecretInput builds the full document a PUT replaces the secret with.
// value is the control_plane secret value, nil for other sources.
func staticSecretInput(spec *centaurv1alpha1.StaticSecretSpec, labels map[string]string, value *string) client.StaticSecretInput {
	in := client.StaticSecretInput{
		ForeignID:   spec.ForeignID,
		Name:        spec.Name,
		Description: spec.Description,
		Labels:      client.Labels(maps.Clone(labels)),
		Kind:        spec.Kind,
		Rules:       []client.RequestRule{},
	}
	if in.Labels == nil {
		in.Labels = client.Labels{}
	}
	if ic := spec.InjectConfig; ic != nil {
		in.InjectConfig = &client.InjectConfig{Header: ic.Header, QueryParam: ic.QueryParam, Formatter: ic.Formatter}
	}
	if rc := spec.ReplaceConfig; rc != nil {
		in.ReplaceConfig = &client.ReplaceConfig{
			ProxyValue:   rc.ProxyValue,
			MatchHeaders: rc.MatchHeaders,
			MatchBody:    rc.MatchBody,
			MatchPath:    rc.MatchPath,
			MatchQuery:   rc.MatchQuery,
			Require:      rc.Require,
		}
	}
	in.Source = secretSource(&spec.Source, value)
	for _, r := range spec.Rules {
		in.Rules = append(in.Rules, client.RequestRule{Host: r.Host, CIDR: r.CIDR, HTTPMethods: r.HTTPMethods, Paths: r.Paths})
	}
	return in
}

func secretSource(s *centaurv1alpha1.SecretSource, value *string) *client.SecretSource {
	cfg := map[string]any{}
	set := func(k string, v any) {
		switch v := v.(type) {
		case *string:
			if v != nil {
				cfg[k] = *v
			}
		case *bool:
			if v != nil {
				cfg[k] = *v
			}
		case string:
			cfg[k] = v
		}
	}
	var typ string
	switch {
	case s.Env != nil:
		typ = envSource
		set("var", s.Env.Var)
	case s.AWSSecretsManager != nil:
		typ = "aws_sm"
		set("secret_id", s.AWSSecretsManager.SecretID)
		set("region", s.AWSSecretsManager.Region)
	case s.AWSSSM != nil:
		typ = "aws_ssm"
		set("name", s.AWSSSM.Name)
		set("region", s.AWSSSM.Region)
		set("with_decryption", s.AWSSSM.WithDecryption)
	case s.OnePassword != nil:
		typ = "1password"
		set("secret_ref", s.OnePassword.SecretRef)
		set("token_env", s.OnePassword.TokenEnv)
	case s.OnePasswordConnect != nil:
		typ = "1password_connect"
		set("secret_ref", s.OnePasswordConnect.SecretRef)
		set("host_env", s.OnePasswordConnect.HostEnv)
		set("token_env", s.OnePasswordConnect.TokenEnv)
	case s.TokenBroker != nil:
		typ = "token_broker"
		set("credential_id", s.TokenBroker.CredentialID)
	case s.ControlPlane != nil:
		return &client.SecretSource{SourceType: "control_plane", Config: cfg, Secret: value}
	}
	set("json_key", s.JSONKey)
	set("ttl", s.TTL)
	return &client.SecretSource{SourceType: typ, Config: cfg}
}

// withServerDefaults fills what the server stores for github_token when
// replace_config or rules are omitted, so the comparison doesn't flap.
func withServerDefaults(in client.StaticSecretInput) client.StaticSecretInput {
	if in.Kind != githubTokenKind {
		return in
	}
	if in.ReplaceConfig == nil {
		in.ReplaceConfig = &client.ReplaceConfig{ProxyValue: githubTokenPlaceholder, MatchHeaders: []string{authorizationHeader}}
	} else {
		rc := *in.ReplaceConfig
		in.ReplaceConfig = &rc
	}
	if in.ReplaceConfig.Require == nil {
		in.ReplaceConfig.Require = new(false)
	}
	if len(in.Rules) == 0 {
		in.Rules = nil
		for _, h := range githubTokenHosts {
			in.Rules = append(in.Rules, client.RequestRule{Host: new(h)})
		}
	}
	return in
}

// staticSecretMatches reports whether the stored secret matches the desired
// document. The control_plane value is never returned, so it isn't compared.
func staticSecretMatches(desired client.StaticSecretInput, observed *client.StaticSecret) bool {
	d := withServerDefaults(desired)
	kind := d.Kind
	if kind == "" {
		kind = "custom"
	}
	return kind == observed.Kind &&
		ptrString(d.Name) == ptrString(observed.Name) &&
		ptrString(d.Description) == ptrString(observed.Description) &&
		maps.Equal(map[string]string(d.Labels), map[string]string(observed.Labels)) &&
		reflect.DeepEqual(d.InjectConfig, observed.InjectConfig) &&
		replaceConfigEqual(d.ReplaceConfig, observed.ReplaceConfig) &&
		sourceEqual(d.Source, observed.Source) &&
		slices.EqualFunc(d.Rules, observed.Rules, ruleEqual)
}

func replaceConfigEqual(a, b *client.ReplaceConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ProxyValue == b.ProxyValue && slices.Equal(a.MatchHeaders, b.MatchHeaders) &&
		ptrBool(a.MatchBody) == ptrBool(b.MatchBody) && ptrBool(a.MatchPath) == ptrBool(b.MatchPath) &&
		ptrBool(a.MatchQuery) == ptrBool(b.MatchQuery) && ptrBool(a.Require) == ptrBool(b.Require)
}

func sourceEqual(a, b *client.SecretSource) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.SourceType == b.SourceType && maps.Equal(configStrings(a.Config), configStrings(b.Config))
}

func configStrings(c map[string]any) map[string]string {
	out := make(map[string]string, len(c))
	for k, v := range c {
		switch v := v.(type) {
		case nil:
		case string:
			out[k] = v
		case bool:
			out[k] = strconv.FormatBool(v)
		case float64:
			out[k] = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			out[k] = fmt.Sprint(v)
		}
	}
	return out
}

func ruleEqual(a, b client.RequestRule) bool {
	return ptrString(a.Host) == ptrString(b.Host) && ptrString(a.CIDR) == ptrString(b.CIDR) &&
		slices.Equal(a.HTTPMethods, b.HTTPMethods) && slices.Equal(a.Paths, b.Paths)
}

func ptrString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptrBool(p *bool) string {
	if p == nil {
		return ""
	}
	return strconv.FormatBool(*p)
}
