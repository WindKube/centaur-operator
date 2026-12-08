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

// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roleassignments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roleassignments/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roleassignments/finalizers,verbs=update
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roles,verbs=get;list;watch

const (
	assignmentRoleRefField = ".spec.roles.roleRef.name"
	assignmentClaimField   = ".status.assignments.claim"
)

type roleAssignmentScope = skeleton.Scope[*centaurv1alpha1.RoleAssignment]

var roleAssignmentKind = skeleton.Kind[*centaurv1alpha1.RoleAssignment]{
	Name:            "roleassignment",
	New:             func() *centaurv1alpha1.RoleAssignment { return &centaurv1alpha1.RoleAssignment{} },
	NewList:         func() ctrlclient.ObjectList { return &centaurv1alpha1.RoleAssignmentList{} },
	DefaultAdoption: centaurv1alpha1.AdoptionPolicyAlways,
	Sync:            syncRoleAssignment,
	Delete: func(ctx context.Context, s *roleAssignmentScope) error {
		for _, a := range s.Obj.Status.Assignments {
			if !a.Managed {
				continue
			}
			if err := s.API.UnassignRole(ctx, s.Status.ID, a.RoleID); err != nil && !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	},
	Watch: func(mgr ctrl.Manager, b *builder.Builder) (*builder.Builder, error) {
		if err := skeleton.IndexField(mgr, &centaurv1alpha1.RoleAssignment{}, assignmentRoleRefField, func(a *centaurv1alpha1.RoleAssignment) []string {
			var names []string
			for _, r := range a.Spec.Roles {
				if r.RoleRef != nil {
					names = append(names, r.RoleRef.Name)
				}
			}
			return names
		}); err != nil {
			return nil, err
		}
		if err := skeleton.IndexField(mgr, &centaurv1alpha1.RoleAssignment{}, assignmentClaimField, func(a *centaurv1alpha1.RoleAssignment) []string {
			var claims []string
			for _, e := range a.Status.Assignments {
				if e.Managed {
					claims = append(claims, a.Status.ID+"/"+e.RoleID)
				}
			}
			return claims
		}); err != nil {
			return nil, err
		}
		return b.Watches(&centaurv1alpha1.Role{},
			skeleton.EnqueueByIndex(mgr.GetClient(), &centaurv1alpha1.RoleAssignmentList{}, assignmentRoleRefField)), nil
	},
}

func roleEntryKey(r centaurv1alpha1.AssignedRole) string {
	if r.RoleRef != nil {
		return refKey(r.RoleRef, "role", nil, nil)
	}
	return refKey(nil, "role", r.Role.ID, r.Role.ForeignID)
}

func syncRoleAssignment(ctx context.Context, s *roleAssignmentScope) error {
	obj, st := s.Obj, &s.Obj.Status
	principalID, err := resolvePrincipal(ctx, s.API, &obj.Spec.Principal)
	if err != nil {
		return err
	}
	prev := map[string]centaurv1alpha1.AssignmentStatus{}
	for _, a := range st.Assignments {
		if st.ID != principalID {
			a.Managed = false
		}
		prev[a.Role] = a
	}
	st.ID = principalID

	roles, err := s.API.ListPrincipalRoles(ctx, principalID)
	if err != nil {
		return err
	}
	held := map[string]bool{}
	for _, r := range roles {
		held[r.ID] = true
	}

	errs := &entryErrors{total: len(obj.Spec.Roles)}
	assignments := make([]centaurv1alpha1.AssignmentStatus, 0, len(obj.Spec.Roles))
	inSpec := map[string]bool{}
	entryByRole := map[string]string{}
	for _, r := range obj.Spec.Roles {
		key := roleEntryKey(r)
		inSpec[key] = true
		as, err := syncAssignment(ctx, s, r, prev[key], held, entryByRole)
		as.Role = key
		as.Ready = err == nil
		as.Message = ""
		if err != nil {
			as.Message = errs.add(key, err)
		}
		assignments = append(assignments, as)
	}
	for key, a := range prev {
		if inSpec[key] || !a.Managed || entryByRole[a.RoleID] != "" {
			continue
		}
		if err := s.API.UnassignRole(ctx, principalID, a.RoleID); err != nil && !client.IsNotFound(err) {
			errs.total++
			a.Ready, a.Message = false, errs.add(key, err)
			assignments = append(assignments, a)
			continue
		}
		s.Event(skeleton.EventDeleted, "Unassigned role %s from %s", a.RoleID, principalID)
	}
	st.Assignments = assignments
	st.RolesReady = errs.ready()
	return errs.err("roles")
}

func syncAssignment(ctx context.Context, s *roleAssignmentScope, r centaurv1alpha1.AssignedRole,
	prev centaurv1alpha1.AssignmentStatus, held map[string]bool, entryByRole map[string]string) (centaurv1alpha1.AssignmentStatus, error) {
	obj, principalID := s.Obj, s.Obj.Status.ID
	roleID, err := resolveRole(ctx, s.Kube, s.API, obj.Namespace, r.RoleRef, r.Role)
	if err != nil {
		return prev, err
	}
	if prev.Managed && prev.RoleID != roleID {
		if err := s.API.UnassignRole(ctx, principalID, prev.RoleID); err != nil && !client.IsNotFound(err) {
			return prev, err
		}
		prev.Managed = false
	}
	if other, ok := entryByRole[roleID]; ok {
		return centaurv1alpha1.AssignmentStatus{RoleID: roleID},
			skeleton.Terminal(centaurv1alpha1.ReasonInvalidSpec, "%s is the same role (%s) as %s", roleEntryKey(r), roleID, other)
	}
	entryByRole[roleID] = roleEntryKey(r)
	as := centaurv1alpha1.AssignmentStatus{RoleID: roleID, Managed: prev.Managed}

	owner, err := claimant(ctx, s.Kube, &centaurv1alpha1.RoleAssignmentList{}, assignmentClaimField,
		principalID+"/"+roleID, obj, as.Managed)
	if err != nil {
		return as, err
	}
	if owner != "" {
		as.Managed = false
		return as, skeleton.Terminal(centaurv1alpha1.ReasonConflict, "RoleAssignment %s already manages role %s of %s", owner, roleID, principalID)
	}

	switch {
	case held[roleID] && as.Managed:
		return as, nil
	case held[roleID]:
		if s.Adoption != centaurv1alpha1.AdoptionPolicyAlways {
			return as, skeleton.Terminal(centaurv1alpha1.ReasonAlreadyExists,
				"%s already holds role %s; set spec.adoptionPolicy: Always to adopt it", principalID, roleID)
		}
		as.Managed = true
		s.Event(skeleton.EventAdopted, "Adopted the assignment of role %s to %s", roleID, principalID)
		return as, nil
	}
	if err := s.API.AssignRole(ctx, principalID, roleID); err != nil {
		return as, err
	}
	if as.Managed {
		s.Event(skeleton.EventRecreated, "Reassigned role %s to %s, which was unassigned in Centaur", roleID, principalID)
	} else {
		s.Event(skeleton.EventCreated, "Assigned role %s to %s", roleID, principalID)
	}
	as.Managed = true
	return as, nil
}
