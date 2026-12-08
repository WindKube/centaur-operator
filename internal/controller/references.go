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
	"strings"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

func resolveRole(ctx context.Context, kube ctrlclient.Reader, api *client.Client, namespace string,
	local *centaurv1alpha1.LocalObjectReference, ext *centaurv1alpha1.RoleReference) (string, error) {
	if local != nil {
		return skeleton.ResolveRef(ctx, kube, namespace, local.Name, &centaurv1alpha1.Role{})
	}
	return skeleton.ResolveExisting(ctx, deref(ext.ID), deref(ext.ForeignID), "Role", centaurv1alpha1.ReasonReferenceNotFound,
		func(ctx context.Context, fid string) (string, error) {
			r, err := api.LookupRole(ctx, fid)
			if err != nil {
				return "", err
			}
			return r.ID, nil
		})
}

func resolveStaticSecret(ctx context.Context, kube ctrlclient.Reader, api *client.Client, namespace string,
	local *centaurv1alpha1.LocalObjectReference, ext *centaurv1alpha1.StaticSecretReference) (string, error) {
	if local != nil {
		return skeleton.ResolveRef(ctx, kube, namespace, local.Name, &centaurv1alpha1.StaticSecret{})
	}
	return skeleton.ResolveExisting(ctx, deref(ext.ID), deref(ext.ForeignID), "Static secret", centaurv1alpha1.ReasonReferenceNotFound,
		func(ctx context.Context, fid string) (string, error) {
			s, err := api.LookupStaticSecret(ctx, fid)
			if err != nil {
				return "", err
			}
			return s.ID, nil
		})
}

// resolvePrincipal looks a principal up and never creates it: a principal
// Centaur hasn't created yet is PrincipalNotFound, retried with backoff.
func resolvePrincipal(ctx context.Context, api *client.Client, ref *centaurv1alpha1.PrincipalReference) (string, error) {
	return skeleton.ResolveExisting(ctx, deref(ref.ID), deref(ref.ForeignID), "Principal", centaurv1alpha1.ReasonPrincipalNotFound,
		func(ctx context.Context, fid string) (string, error) {
			p, err := api.LookupPrincipal(ctx, fid)
			if err != nil {
				return "", err
			}
			return p.ID, nil
		})
}

func refKey(local *centaurv1alpha1.LocalObjectReference, kind string, id, foreignID *string) string {
	switch {
	case local != nil:
		return kind + "Ref/" + local.Name
	case id != nil:
		return kind + ".id/" + *id
	default:
		return kind + ".foreignID/" + deref(foreignID)
	}
}

// claimant returns another object of list's kind, in any namespace, whose
// field index holds key, or "" if there is none. An object that doesn't hold
// the claim yet yields to any claimant; when both hold it (they claimed it at
// the same time), the older one wins, ties broken by namespace/name.
func claimant(ctx context.Context, c ctrlclient.Reader, list ctrlclient.ObjectList, field, key string, obj ctrlclient.Object, held bool) (string, error) {
	l := list.DeepCopyObject().(ctrlclient.ObjectList)
	if err := c.List(ctx, l, ctrlclient.MatchingFields{field: key}); err != nil {
		return "", err
	}
	self := obj.GetNamespace() + "/" + obj.GetName()
	var winner string
	err := meta.EachListItem(l, func(item runtime.Object) error {
		o := item.(ctrlclient.Object)
		name := o.GetNamespace() + "/" + o.GetName()
		if name == self {
			return nil
		}
		ot, st := o.GetCreationTimestamp(), obj.GetCreationTimestamp()
		if !held || ot.Before(&st) || (ot.Equal(&st) && name < self) {
			winner = name
		}
		return nil
	})
	return winner, err
}

// entryErrors collects the errors of list entries (grants, assignments).
type entryErrors struct {
	total int
	errs  []string
	worst *skeleton.Error
}

func (e *entryErrors) add(key string, err error) string {
	c := skeleton.Classify(err)
	if e.worst == nil || (e.worst.Terminal && !c.Terminal) {
		e.worst = c
	}
	e.errs = append(e.errs, key+": "+c.Message)
	return c.Message
}

func (e *entryErrors) ready() string {
	return fmt.Sprintf("%d/%d", e.total-len(e.errs), e.total)
}

// err summarises the failed entries with the reason of the most urgent one:
// a transient error is retried with backoff, terminal ones wait for the sync period.
func (e *entryErrors) err(noun string) error {
	if e.worst == nil {
		return nil
	}
	msg := fmt.Sprintf("%d of %d %s not ready: %s", len(e.errs), e.total, noun, strings.Join(e.errs, "; "))
	if e.worst.Terminal {
		return skeleton.Terminal(e.worst.Reason, "%s", msg)
	}
	return &skeleton.Error{Reason: e.worst.Reason, Message: msg, Err: e.worst.Err}
}
