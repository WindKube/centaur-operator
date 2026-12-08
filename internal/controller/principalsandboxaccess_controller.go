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

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

// +kubebuilder:rbac:groups=centaur.windkube.com,resources=principalsandboxaccesses,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=principalsandboxaccesses/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch

const sandboxAccessPrincipalField = ".status.id"

type sandboxAccessScope = skeleton.Scope[*centaurv1alpha1.PrincipalSandboxAccess]

var principalSandboxAccessKind = skeleton.Kind[*centaurv1alpha1.PrincipalSandboxAccess]{
	Name:        "principalsandboxaccess",
	New:         func() *centaurv1alpha1.PrincipalSandboxAccess { return &centaurv1alpha1.PrincipalSandboxAccess{} },
	NewList:     func() ctrlclient.ObjectList { return &centaurv1alpha1.PrincipalSandboxAccessList{} },
	NoFinalizer: true,
	Sync:        syncPrincipalSandboxAccess,
	Watch: func(mgr ctrl.Manager, b *builder.Builder) (*builder.Builder, error) {
		return b, skeleton.IndexField(mgr, &centaurv1alpha1.PrincipalSandboxAccess{}, sandboxAccessPrincipalField,
			func(p *centaurv1alpha1.PrincipalSandboxAccess) []string {
				if p.Status.ID == "" {
					return nil
				}
				return []string{p.Status.ID}
			})
	},
}

func syncPrincipalSandboxAccess(ctx context.Context, s *sandboxAccessScope) error {
	obj := s.Obj
	principalID, err := resolvePrincipal(ctx, s.API, &obj.Spec.Principal)
	if err != nil {
		return err
	}
	owner, err := claimant(ctx, s.Kube, &centaurv1alpha1.PrincipalSandboxAccessList{}, sandboxAccessPrincipalField,
		principalID, obj, s.Status.ID == principalID)
	if err != nil {
		return err
	}
	if owner != "" {
		s.Status.ID = ""
		return skeleton.Terminal(centaurv1alpha1.ReasonConflict, "PrincipalSandboxAccess %s already manages principal %s", owner, principalID)
	}
	s.Status.ID = principalID

	p, err := s.API.GetPrincipal(ctx, principalID)
	if err != nil {
		if client.IsNotFound(err) {
			return skeleton.Transient(centaurv1alpha1.ReasonPrincipalNotFound, "Principal %s not found in Centaur", principalID)
		}
		return err
	}
	spec := obj.Spec
	if matches(spec.RepoCache, p.SandboxRepoCache) && matches(spec.ObservabilityEnabled, p.SandboxObservabilityEnabled) &&
		matches(spec.SessionsReadEnabled, p.SandboxSessionsReadEnabled) && matches(spec.WorkflowsReadEnabled, p.SandboxWorkflowsReadEnabled) &&
		matches(spec.WorkflowsWriteEnabled, p.SandboxWorkflowsWriteEnabled) {
		return nil
	}
	if _, err := s.API.UpdatePrincipalSandboxAccess(ctx, principalID, client.SandboxAccess{
		RepoCache:             spec.RepoCache,
		ObservabilityEnabled:  spec.ObservabilityEnabled,
		SessionsReadEnabled:   spec.SessionsReadEnabled,
		WorkflowsReadEnabled:  spec.WorkflowsReadEnabled,
		WorkflowsWriteEnabled: spec.WorkflowsWriteEnabled,
	}); err != nil {
		return err
	}
	s.Updated("Updated the sandbox access of principal %s", principalID)
	return nil
}

func matches[T comparable](want *T, got T) bool {
	return want == nil || *want == got
}
