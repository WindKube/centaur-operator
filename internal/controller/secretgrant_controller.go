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

// +kubebuilder:rbac:groups=centaur.windkube.com,resources=secretgrants,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=secretgrants/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=secretgrants/finalizers,verbs=update
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=roles;staticsecrets,verbs=get;list;watch

const (
	grantRoleRefField   = ".spec.grantee.roleRef.name"
	grantSecretRefField = ".spec.secrets.staticSecretRef.name"
	grantClaimField     = ".status.grants.claim"
)

type secretGrantScope = skeleton.Scope[*centaurv1alpha1.SecretGrant]

var secretGrantKind = skeleton.Kind[*centaurv1alpha1.SecretGrant]{
	Name:            "secretgrant",
	New:             func() *centaurv1alpha1.SecretGrant { return &centaurv1alpha1.SecretGrant{} },
	NewList:         func() ctrlclient.ObjectList { return &centaurv1alpha1.SecretGrantList{} },
	DefaultAdoption: centaurv1alpha1.AdoptionPolicyAlways,
	Sync:            syncSecretGrant,
	Delete: func(ctx context.Context, s *secretGrantScope) error {
		for _, g := range s.Obj.Status.Grants {
			if g.GrantID == "" {
				continue
			}
			if err := s.API.DeleteGrant(ctx, g.GrantID); err != nil && !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	},
	Watch: func(mgr ctrl.Manager, b *builder.Builder) (*builder.Builder, error) {
		list := &centaurv1alpha1.SecretGrantList{}
		if err := skeleton.IndexField(mgr, &centaurv1alpha1.SecretGrant{}, grantRoleRefField, func(g *centaurv1alpha1.SecretGrant) []string {
			if r := g.Spec.Grantee.RoleRef; r != nil {
				return []string{r.Name}
			}
			return nil
		}); err != nil {
			return nil, err
		}
		if err := skeleton.IndexField(mgr, &centaurv1alpha1.SecretGrant{}, grantSecretRefField, func(g *centaurv1alpha1.SecretGrant) []string {
			var names []string
			for _, e := range g.Spec.Secrets {
				if e.StaticSecretRef != nil {
					names = append(names, e.StaticSecretRef.Name)
				}
			}
			return names
		}); err != nil {
			return nil, err
		}
		if err := skeleton.IndexField(mgr, &centaurv1alpha1.SecretGrant{}, grantClaimField, func(g *centaurv1alpha1.SecretGrant) []string {
			var claims []string
			for _, e := range g.Status.Grants {
				if e.GrantID != "" {
					claims = append(claims, grantClaim(g.Status.ID, e.SecretID))
				}
			}
			return claims
		}); err != nil {
			return nil, err
		}
		return b.
			Watches(&centaurv1alpha1.Role{}, skeleton.EnqueueByIndex(mgr.GetClient(), list, grantRoleRefField)).
			Watches(&centaurv1alpha1.StaticSecret{}, skeleton.EnqueueByIndex(mgr.GetClient(), list, grantSecretRefField)), nil
	},
}

func grantClaim(granteeID, secretID string) string { return granteeID + "/" + secretID }

func secretEntryKey(e centaurv1alpha1.GrantedSecret) string {
	if e.StaticSecretRef != nil {
		return refKey(e.StaticSecretRef, "staticSecret", nil, nil)
	}
	return refKey(nil, "staticSecret", e.StaticSecret.ID, e.StaticSecret.ForeignID)
}

func resolveGrantee(ctx context.Context, s *secretGrantScope) (id string, role bool, err error) {
	g, ns := s.Obj.Spec.Grantee, s.Obj.Namespace
	if g.Principal != nil {
		id, err = resolvePrincipal(ctx, s.API, g.Principal)
		return id, false, err
	}
	id, err = resolveRole(ctx, s.Kube, s.API, ns, g.RoleRef, g.Role)
	return id, true, err
}

func syncSecretGrant(ctx context.Context, s *secretGrantScope) error {
	obj, st := s.Obj, &s.Obj.Status
	granteeID, isRole, err := resolveGrantee(ctx, s)
	if err != nil {
		return err
	}
	prev := map[string]centaurv1alpha1.GrantStatus{}
	for _, g := range st.Grants {
		if st.ID != granteeID {
			g.GrantID = ""
		}
		prev[g.Secret] = g
	}
	st.ID = granteeID

	var existing []client.Grant
	if isRole {
		existing, err = s.API.ListRoleGrants(ctx, granteeID)
	} else {
		existing, err = s.API.ListPrincipalGrants(ctx, granteeID)
	}
	if err != nil {
		return err
	}
	bySecret := map[string]client.Grant{}
	for _, g := range existing {
		bySecret[g.SecretID()] = g
	}

	errs := &entryErrors{total: len(obj.Spec.Secrets)}
	grants := make([]centaurv1alpha1.GrantStatus, 0, len(obj.Spec.Secrets))
	inSpec := map[string]bool{}
	entryBySecret := map[string]string{}
	for _, e := range obj.Spec.Secrets {
		key := secretEntryKey(e)
		inSpec[key] = true
		gs, err := syncGrant(ctx, s, e, prev[key], isRole, bySecret, entryBySecret)
		gs.Secret = key
		gs.Ready = err == nil
		gs.Message = ""
		if err != nil {
			gs.Message = errs.add(key, err)
		}
		grants = append(grants, gs)
	}
	held := map[string]bool{}
	for _, g := range grants {
		held[g.GrantID] = true
	}
	for key, g := range prev {
		if inSpec[key] || g.GrantID == "" || held[g.GrantID] {
			continue
		}
		if err := s.API.DeleteGrant(ctx, g.GrantID); err != nil && !client.IsNotFound(err) {
			errs.total++
			g.Ready, g.Message = false, errs.add(key, err)
			grants = append(grants, g)
			continue
		}
		s.Event(skeleton.EventDeleted, "Deleted grant %s of %s", g.GrantID, g.SecretID)
	}
	st.Grants = grants
	st.GrantsReady = errs.ready()
	return errs.err("grants")
}

func syncGrant(ctx context.Context, s *secretGrantScope, e centaurv1alpha1.GrantedSecret, prev centaurv1alpha1.GrantStatus,
	isRole bool, bySecret map[string]client.Grant, entryBySecret map[string]string) (centaurv1alpha1.GrantStatus, error) {
	obj, granteeID := s.Obj, s.Obj.Status.ID
	secretID, err := resolveStaticSecret(ctx, s.Kube, s.API, obj.Namespace, e.StaticSecretRef, e.StaticSecret)
	if err != nil {
		return prev, err
	}
	if prev.GrantID != "" && prev.SecretID != secretID {
		if err := s.API.DeleteGrant(ctx, prev.GrantID); err != nil && !client.IsNotFound(err) {
			return prev, err
		}
		prev.GrantID = ""
	}
	if other, ok := entryBySecret[secretID]; ok {
		return centaurv1alpha1.GrantStatus{SecretID: secretID},
			skeleton.Terminal(centaurv1alpha1.ReasonInvalidSpec, "%s is the same secret (%s) as %s", secretEntryKey(e), secretID, other)
	}
	entryBySecret[secretID] = secretEntryKey(e)
	gs := centaurv1alpha1.GrantStatus{SecretID: secretID, GrantID: prev.GrantID}

	owner, err := claimant(ctx, s.Kube, &centaurv1alpha1.SecretGrantList{}, grantClaimField,
		grantClaim(granteeID, secretID), obj, gs.GrantID != "")
	if err != nil {
		return gs, err
	}
	if owner != "" {
		gs.GrantID = ""
		return gs, skeleton.Terminal(centaurv1alpha1.ReasonConflict, "SecretGrant %s already manages the grant of %s to %s", owner, secretID, granteeID)
	}

	if g, ok := bySecret[secretID]; ok {
		if g.ID == gs.GrantID {
			return gs, nil
		}
		if s.Adoption != centaurv1alpha1.AdoptionPolicyAlways {
			return gs, skeleton.Terminal(centaurv1alpha1.ReasonAlreadyExists,
				"%s already holds %s as %s; set spec.adoptionPolicy: Always to adopt it", granteeID, secretID, g.ID)
		}
		gs.GrantID = g.ID
		s.Event(skeleton.EventAdopted, "Adopted grant %s of %s to %s", g.ID, secretID, granteeID)
		return gs, nil
	}

	var g *client.Grant
	if isRole {
		g, err = s.API.GrantToRole(ctx, granteeID, secretID)
	} else {
		g, err = s.API.GrantToPrincipal(ctx, granteeID, secretID)
	}
	if err != nil {
		return gs, err
	}
	reason, verb := skeleton.EventCreated, "Granted"
	if gs.GrantID != "" {
		reason, verb = skeleton.EventRecreated, "Regranted"
	}
	gs.GrantID = g.ID
	s.Event(reason, "%s %s to %s as %s", verb, secretID, granteeID, g.ID)
	return gs, nil
}
