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
package skeleton

import (
	"context"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

// ResolveRef returns the Centaur ID of the resource ref, named name in namespace.
// A missing resource is ReferenceNotFound; one that isn't Ready is ReferenceNotReady.
func ResolveRef(ctx context.Context, c ctrlclient.Reader, namespace, name string, ref Object) (string, error) {
	kind := kindOf(c, ref)
	if err := c.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, ref); err != nil {
		if ctrlclient.IgnoreNotFound(err) == nil {
			return "", Transient(centaurv1alpha1.ReasonReferenceNotFound, "%s %q not found", kind, name)
		}
		return "", err
	}
	_, st := ref.Managed()
	if !meta.IsStatusConditionTrue(st.Conditions, centaurv1alpha1.ConditionReady) || st.ID == "" {
		return "", Transient(centaurv1alpha1.ReasonReferenceNotReady, "%s %q is not Ready", kind, name)
	}
	return st.ID, nil
}

// ResolveExisting resolves an existing Centaur object given by id or foreignID:
// id is returned as is, foreignID goes through lookup. A failed lookup is a
// transient error with notFoundReason (ReferenceNotFound or PrincipalNotFound).
func ResolveExisting(ctx context.Context, id, foreignID, what, notFoundReason string,
	lookup func(ctx context.Context, foreignID string) (string, error)) (string, error) {
	if id != "" {
		return id, nil
	}
	oid, err := lookup(ctx, foreignID)
	if client.IsNotFound(err) {
		return "", Transient(notFoundReason, "%s with foreignID %q not found in Centaur", what, foreignID)
	}
	return oid, err
}

// IndexField registers a field index on obj's kind.
func IndexField[T ctrlclient.Object](mgr ctrl.Manager, obj T, field string, values func(T) []string) error {
	return mgr.GetFieldIndexer().IndexField(context.Background(), obj, field, func(o ctrlclient.Object) []string {
		return values(o.(T))
	})
}

// EnqueueByIndex maps a changed object to the objects of list's kind in the same
// namespace whose field index holds its name.
func EnqueueByIndex(c ctrlclient.Reader, list ctrlclient.ObjectList, field string) handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, o ctrlclient.Object) []reconcile.Request {
		l := list.DeepCopyObject().(ctrlclient.ObjectList)
		if err := c.List(ctx, l, ctrlclient.InNamespace(o.GetNamespace()), ctrlclient.MatchingFields{field: o.GetName()}); err != nil {
			ctrl.LoggerFrom(ctx).Error(err, "Failed to list dependents", "field", field)
			return nil
		}
		var reqs []reconcile.Request
		_ = meta.EachListItem(l, func(item runtime.Object) error {
			m := item.(metav1.Object)
			reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: m.GetNamespace(), Name: m.GetName()}})
			return nil
		})
		return reqs
	})
}

func kindOf(c ctrlclient.Reader, obj runtime.Object) string {
	if cl, ok := c.(ctrlclient.Client); ok {
		if gvk, err := cl.GroupVersionKindFor(obj); err == nil {
			return gvk.Kind
		}
	}
	return "Resource"
}
