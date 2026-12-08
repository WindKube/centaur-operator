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
	"fmt"
	"maps"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roles,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roles/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roles/finalizers,verbs=update

var roleKind = skeleton.Kind[*centaurv1alpha1.Role]{
	Name:            "role",
	New:             func() *centaurv1alpha1.Role { return &centaurv1alpha1.Role{} },
	NewList:         func() ctrlclient.ObjectList { return &centaurv1alpha1.RoleList{} },
	DefaultAdoption: centaurv1alpha1.AdoptionPolicyIfOwned,
	Sync:            syncRole,
	Delete: func(ctx context.Context, s *skeleton.Scope[*centaurv1alpha1.Role]) error {
		return s.API.DeleteRole(ctx, s.Status.ID)
	},
}

func syncRole(ctx context.Context, s *skeleton.Scope[*centaurv1alpha1.Role]) error {
	spec := s.Obj.Spec
	desired := client.RoleInput{
		ForeignID: spec.ForeignID,
		Labels:    skeleton.WithOwnerLabels(spec.Labels, s.OwnerLabels()),
	}
	if spec.Name != "" {
		desired.Name = &spec.Name
	}

	var observed *client.Role
	recreate := false
	if s.Status.ID != "" {
		r, err := s.API.GetRole(ctx, s.Status.ID)
		switch {
		case client.IsNotFound(err):
			recreate = true
		case err != nil:
			return err
		default:
			observed = r
		}
	}

	if observed == nil {
		r, err := s.API.LookupRole(ctx, spec.ForeignID)
		switch {
		case client.IsNotFound(err):
			created, err := s.API.PutRole(ctx, spec.ForeignID, desired)
			if err != nil {
				return err
			}
			old := s.Status.ID
			s.Status.ID = created.ID
			if recreate {
				s.Event(skeleton.EventRecreated, "Recreated role %s: %s was deleted outside the operator", created.ID, old)
			} else {
				s.Event(skeleton.EventCreated, "Created role %s", created.ID)
			}
			return nil
		case err != nil:
			return err
		}
		if r.ID != s.Status.ID {
			if err := s.CheckAdoption(r.Labels, fmt.Sprintf("Role with foreignID %q", spec.ForeignID)); err != nil {
				return err
			}
			s.Status.ID = r.ID
			s.Event(skeleton.EventAdopted, "Adopted role %s", r.ID)
		}
		observed = r
	}

	if roleMatches(observed, desired) {
		return nil
	}
	if _, err := s.API.PutRole(ctx, s.Status.ID, desired); err != nil {
		return err
	}
	s.Updated("Updated role %s", s.Status.ID)
	return nil
}

func roleMatches(observed *client.Role, desired client.RoleInput) bool {
	return deref(observed.ForeignID) == desired.ForeignID &&
		deref(observed.Name) == deref(desired.Name) &&
		maps.Equal(observed.Labels, desired.Labels)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
