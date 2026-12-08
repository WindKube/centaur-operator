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

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// StaticSecretSpec defines a Centaur static secret (ssr_...).
// +kubebuilder:validation:XValidation:rule="self.kind == 'github_token' || has(self.injectConfig) != has(self.replaceConfig)",message="a custom secret needs exactly one of injectConfig or replaceConfig"
// +kubebuilder:validation:XValidation:rule="self.kind != 'github_token' || !has(self.injectConfig)",message="injectConfig is not allowed for github_token",fieldPath=".injectConfig"
// +kubebuilder:validation:XValidation:rule="self.kind != 'github_token' || !has(self.replaceConfig) || (self.replaceConfig.proxyValue == 'GITHUB_TOKEN' && has(self.replaceConfig.matchHeaders) && self.replaceConfig.matchHeaders == ['Authorization'] && !has(self.replaceConfig.matchBody) && !has(self.replaceConfig.matchPath) && !has(self.replaceConfig.matchQuery) && (!has(self.replaceConfig.require) || !self.replaceConfig.require))",message="github_token replaceConfig must be exactly {proxyValue: GITHUB_TOKEN, matchHeaders: [Authorization]} with require false or unset; omit it to get that",fieldPath=".replaceConfig"
// +kubebuilder:validation:XValidation:rule="self.kind != 'github_token' || !has(self.rules) || (size(self.rules) > 0 && self.rules.all(r, has(r.host) && r.host in ['api.github.com', 'github.com', 'api.githubcopilot.com'] && !has(r.cidr) && !has(r.httpMethods) && !has(r.paths)))",message="github_token rules may only set host, to one of api.github.com, github.com, api.githubcopilot.com; omit rules to get all three",fieldPath=".rules"
type StaticSecretSpec struct {
	ManagedSpec `json:",inline"`

	// foreignID is the secret's unique key in Centaur. Immutable.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9._~-]+$`
	// +kubebuilder:validation:XValidation:rule="!self.startsWith('ssr_')",message="foreignID must not start with ssr_ (OID prefix)"
	// +kubebuilder:validation:XValidation:rule="!self.startsWith('infra-')",message="foreignID must not start with infra-: api-rs owns and rewrites infra-* secrets"
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="foreignID is immutable"
	ForeignID string `json:"foreignID"`

	// name is the display name.
	// +optional
	// +kubebuilder:validation:MaxLength=253
	Name *string `json:"name,omitempty"`

	// description of the secret.
	// +optional
	// +kubebuilder:validation:MaxLength=4096
	Description *string `json:"description,omitempty"`

	// labels are the secret's Centaur labels. The k8s.windkube.com/ prefix is reserved for ownership labels.
	// +optional
	// +kubebuilder:validation:MaxProperties=64
	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.startsWith('k8s.windkube.com/'))",message="label keys with the k8s.windkube.com/ prefix are reserved"
	Labels map[string]string `json:"labels,omitempty"`

	// kind is the credential profile. github_token only allows the canonical
	// GITHUB_TOKEN replacement in Authorization and GitHub hosts; omitted
	// replaceConfig and rules take the server defaults.
	// +optional
	// +kubebuilder:default=custom
	// +kubebuilder:validation:Enum=custom;github_token
	Kind string `json:"kind,omitempty"`

	// injectConfig adds the secret to matching requests as a header or query parameter.
	// +optional
	InjectConfig *InjectConfig `json:"injectConfig,omitempty"`

	// replaceConfig substitutes a placeholder the sandbox sends with the secret.
	// +optional
	ReplaceConfig *ReplaceConfig `json:"replaceConfig,omitempty"`

	// source says where the proxy resolves the secret value from.
	// +required
	Source SecretSource `json:"source"`

	// rules are the ordered request rules the secret applies to.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	Rules []RequestRule `json:"rules,omitempty"`
}

// InjectConfig sets the secret as a header or query parameter.
// +kubebuilder:validation:ExactlyOneOf=header;queryParam
type InjectConfig struct {
	// header to set.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	Header *string `json:"header,omitempty"`

	// queryParam to set.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	QueryParam *string `json:"queryParam,omitempty"`

	// formatter is a Go template for the value, for example `Bearer {{ .Value }}`.
	// +optional
	// +kubebuilder:validation:MaxLength=1024
	Formatter *string `json:"formatter,omitempty"`
}

// ReplaceConfig substitutes a placeholder with the secret.
type ReplaceConfig struct {
	// proxyValue is the placeholder value to replace.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1024
	ProxyValue string `json:"proxyValue"`

	// matchHeaders are the headers to search for the placeholder.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:items:MaxLength=256
	MatchHeaders []string `json:"matchHeaders,omitempty"`

	// matchBody searches the request body.
	// +optional
	MatchBody *bool `json:"matchBody,omitempty"`

	// matchPath searches the request path.
	// +optional
	MatchPath *bool `json:"matchPath,omitempty"`

	// matchQuery searches the query string.
	// +optional
	MatchQuery *bool `json:"matchQuery,omitempty"`

	// require fails requests that don't carry the placeholder.
	// +optional
	Require *bool `json:"require,omitempty"`
}

// RequestRule matches requests by host or CIDR, and optionally method and path.
// +kubebuilder:validation:ExactlyOneOf=host;cidr
type RequestRule struct {
	// host to match.
	// +optional
	// +kubebuilder:validation:MaxLength=253
	Host *string `json:"host,omitempty"`

	// cidr is the destination CIDR to match.
	// +optional
	// +kubebuilder:validation:MaxLength=64
	CIDR *string `json:"cidr,omitempty"`

	// httpMethods to match. Empty matches all.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=9
	// +kubebuilder:validation:items:Enum=GET;HEAD;POST;PUT;PATCH;DELETE;OPTIONS;CONNECT;*
	HTTPMethods []string `json:"httpMethods,omitempty"`

	// paths are path prefixes to match, each starting with /. Empty matches all.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	// +kubebuilder:validation:items:Pattern=`^/`
	Paths []string `json:"paths,omitempty"`
}

// SecretSource says where the value comes from. Exactly one member is set.
// +kubebuilder:validation:ExactlyOneOf=env;awsSecretsManager;awsSSM;onePassword;onePasswordConnect;tokenBroker;controlPlane
// +kubebuilder:validation:XValidation:rule="!has(self.controlPlane) || (!has(self.jsonKey) && !has(self.ttl))",message="jsonKey and ttl are not allowed with controlPlane"
type SecretSource struct {
	// env reads the value from an environment variable of the proxy.
	// +optional
	Env *EnvSource `json:"env,omitempty"`

	// awsSecretsManager reads the value from AWS Secrets Manager.
	// +optional
	AWSSecretsManager *AWSSecretsManagerSource `json:"awsSecretsManager,omitempty"`

	// awsSSM reads the value from AWS SSM Parameter Store.
	// +optional
	AWSSSM *AWSSSMSource `json:"awsSSM,omitempty"`

	// onePassword reads the value with the 1Password CLI.
	// +optional
	OnePassword *OnePasswordSource `json:"onePassword,omitempty"`

	// onePasswordConnect reads the value from a 1Password Connect server.
	// +optional
	OnePasswordConnect *OnePasswordConnectSource `json:"onePasswordConnect,omitempty"`

	// tokenBroker reads the value from a token broker credential.
	// +optional
	TokenBroker *TokenBrokerSource `json:"tokenBroker,omitempty"`

	// controlPlane stores the value in Centaur, pushed from a Kubernetes Secret in this namespace.
	// +optional
	ControlPlane *ControlPlaneSource `json:"controlPlane,omitempty"`

	// jsonKey picks a key out of a JSON value. Not with controlPlane.
	// +optional
	// +kubebuilder:validation:MaxLength=256
	JSONKey *string `json:"jsonKey,omitempty"`

	// ttl is how long the proxy caches the value, for example 5m. Not with controlPlane.
	// +optional
	// +kubebuilder:validation:MaxLength=32
	TTL *string `json:"ttl,omitempty"`
}

type EnvSource struct {
	// var is the environment variable holding the value.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	Var string `json:"var"`
}

type AWSSecretsManagerSource struct {
	// secretID is the Secrets Manager secret ID or ARN.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=2048
	SecretID string `json:"secretID"`

	// region is the AWS region.
	// +optional
	// +kubebuilder:validation:MaxLength=64
	Region *string `json:"region,omitempty"`
}

type AWSSSMSource struct {
	// name is the parameter name.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=2048
	Name string `json:"name"`

	// region is the AWS region.
	// +optional
	// +kubebuilder:validation:MaxLength=64
	Region *string `json:"region,omitempty"`

	// withDecryption decrypts SecureString parameters.
	// +optional
	WithDecryption *bool `json:"withDecryption,omitempty"`
}

type OnePasswordSource struct {
	// secretRef is the secret reference (op://...).
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1024
	SecretRef string `json:"secretRef"`

	// tokenEnv is the environment variable holding the 1Password token.
	// +optional
	// +kubebuilder:validation:MaxLength=256
	TokenEnv *string `json:"tokenEnv,omitempty"`
}

type OnePasswordConnectSource struct {
	// secretRef is the secret reference (op://...).
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1024
	SecretRef string `json:"secretRef"`

	// hostEnv is the environment variable holding the Connect host.
	// +optional
	// +kubebuilder:validation:MaxLength=256
	HostEnv *string `json:"hostEnv,omitempty"`

	// tokenEnv is the environment variable holding the Connect token.
	// +optional
	// +kubebuilder:validation:MaxLength=256
	TokenEnv *string `json:"tokenEnv,omitempty"`
}

type TokenBrokerSource struct {
	// credentialID is the broker credential OID (bcr_...) or foreign_id.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	CredentialID string `json:"credentialID"`
}

type ControlPlaneSource struct {
	// valueFrom is where the value is read from.
	// +required
	ValueFrom ControlPlaneValueSource `json:"valueFrom"`
}

type ControlPlaneValueSource struct {
	// secretKeyRef selects a key of a Secret in this namespace.
	// +required
	SecretKeyRef SecretKeySelector `json:"secretKeyRef"`
}

// StaticSecretStatus is the observed state of a StaticSecret.
type StaticSecretStatus struct {
	ManagedStatus `json:",inline"`

	// sourceSecretVersion is the resourceVersion of the controlPlane Secret
	// whose value was last pushed. The value itself is never compared: the
	// API doesn't return it.
	// +optional
	SourceSecretVersion string `json:"sourceSecretVersion,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=csecret,categories=centaur
// +kubebuilder:printcolumn:name="Foreign-ID",type=string,JSONPath=".spec.foreignID"
// +kubebuilder:printcolumn:name="ID",type=string,JSONPath=".status.id"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].status"
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=".status.conditions[?(@.type==\"Ready\")].reason"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="Last-Sync",type=date,JSONPath=".status.lastSyncTime",priority=1
// +kubebuilder:printcolumn:name="Connection",type=string,JSONPath=".spec.connectionRef.name",priority=1

// StaticSecret is a Centaur static secret: a credential the sandbox proxy
// injects into, or substitutes in, requests that match its rules.
type StaticSecret struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of StaticSecret
	// +required
	Spec StaticSecretSpec `json:"spec"`

	// status defines the observed state of StaticSecret
	// +optional
	Status StaticSecretStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// StaticSecretList contains a list of StaticSecret
type StaticSecretList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []StaticSecret `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &StaticSecret{}, &StaticSecretList{})
		return nil
	})
}

func (s *StaticSecret) GetConnectionName() string { return s.Spec.ConnectionRef.Name }

func (s *StaticSecret) Managed() (*ManagedSpec, *ManagedStatus) {
	return &s.Spec.ManagedSpec, &s.Status.ManagedStatus
}
