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
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/centaur"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

const apiKeySecretField = ".spec.apiKeySecretRef.name"

// ConnectionReconciler probes a Centaur Console and holds the Connection's
// finalizer while dependents still reference it.
type ConnectionReconciler struct {
	ctrlclient.Client
	Clients    *centaur.ClientCache
	Recorder   events.EventRecorder
	Dependents []skeleton.Dependent
}

// +kubebuilder:rbac:groups=centaur.windkube.com,resources=connections,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=connections/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=connections/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch

func (r *ConnectionReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	conn := &centaurv1alpha1.Connection{}
	if err := r.Get(ctx, req.NamespacedName, conn); err != nil {
		return ctrl.Result{}, ctrlclient.IgnoreNotFound(err)
	}
	if !conn.DeletionTimestamp.IsZero() {
		return r.finalize(ctx, conn)
	}
	if controllerutil.AddFinalizer(conn, centaurv1alpha1.Finalizer) {
		if err := r.Update(ctx, conn); err != nil {
			return ctrl.Result{}, err
		}
	}

	orig := conn.DeepCopy()
	status, reason, msg, probeErr := r.probe(ctx, conn)
	skeleton.MarkReady(r.Recorder, conn, &conn.Status.Conditions, status, reason, msg)
	conn.Status.ObservedGeneration = conn.Generation
	if status == metav1.ConditionTrue {
		now := metav1.Now()
		conn.Status.LastSyncTime = &now
	}
	if err := skeleton.PatchStatus(ctx, r.Client, conn, orig); err != nil {
		return ctrl.Result{}, err
	}
	if probeErr != nil {
		return ctrl.Result{}, probeErr
	}
	switch reason {
	case centaurv1alpha1.ReasonSecretNotFound, centaurv1alpha1.ReasonSecretNotAllowed, centaurv1alpha1.ReasonEndpointNotAllowed:
		return ctrl.Result{}, nil
	}
	return skeleton.Done(conn)
}

// probe returns the Ready condition for conn, plus an error when the failure is
// transient and the request should back off.
func (r *ConnectionReconciler) probe(ctx context.Context, conn *centaurv1alpha1.Connection) (metav1.ConditionStatus, string, string, error) {
	c, err := r.Clients.Client(ctx, conn)
	var secretErr *centaur.SecretNotFoundError
	var notAllowedErr *centaur.SecretNotAllowedError
	var endpointErr *centaur.EndpointNotAllowedError
	var configErr *centaur.InvalidConfigError
	switch {
	case errors.As(err, &secretErr):
		return metav1.ConditionFalse, centaurv1alpha1.ReasonSecretNotFound, secretErr.Error(), nil
	case errors.As(err, &notAllowedErr):
		return metav1.ConditionFalse, centaurv1alpha1.ReasonSecretNotAllowed, err.Error(), nil
	case errors.As(err, &endpointErr):
		return metav1.ConditionFalse, centaurv1alpha1.ReasonEndpointNotAllowed, err.Error(), nil
	case errors.As(err, &configErr):
		return metav1.ConditionFalse, centaurv1alpha1.ReasonInvalidSpec, err.Error(), nil
	case err != nil:
		return metav1.ConditionFalse, centaurv1alpha1.ReasonAPIError, err.Error(), err
	}

	_, err = c.LookupRole(ctx, "infra")
	var apiErr *client.APIError
	switch {
	case err == nil:
		return metav1.ConditionTrue, centaurv1alpha1.ReasonReconciled, "Connected to " + conn.Spec.Endpoint, nil
	case client.IsNotFound(err):
		return metav1.ConditionFalse, centaurv1alpha1.ReasonInvalidSpec,
			"The endpoint has no Centaur role infra, so it is not a Centaur Console API: " + err.Error(), nil
	case errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden):
		return metav1.ConditionFalse, centaurv1alpha1.ReasonUnauthorized, "The Console rejected the API key: " + err.Error(), nil
	default:
		return metav1.ConditionFalse, centaurv1alpha1.ReasonAPIError, err.Error(), err
	}
}

func (r *ConnectionReconciler) finalize(ctx context.Context, conn *centaurv1alpha1.Connection) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(conn, centaurv1alpha1.Finalizer) {
		return ctrl.Result{}, nil
	}
	users, err := r.users(ctx, conn)
	if err != nil {
		return ctrl.Result{}, err
	}
	if len(users) > 0 {
		orig := conn.DeepCopy()
		skeleton.MarkReady(r.Recorder, conn, &conn.Status.Conditions, metav1.ConditionFalse,
			centaurv1alpha1.ReasonDeletionBlocked,
			fmt.Sprintf("Waiting for %d objects using this Connection to be deleted: %s", len(users), strings.Join(users, ", ")))
		return ctrl.Result{}, skeleton.PatchStatus(ctx, r.Client, conn, orig)
	}
	r.Clients.Forget(types.NamespacedName{Namespace: conn.Namespace, Name: conn.Name})
	controllerutil.RemoveFinalizer(conn, centaurv1alpha1.Finalizer)
	return ctrl.Result{}, ctrlclient.IgnoreNotFound(r.Update(ctx, conn))
}

// users lists the dependents referencing conn as Kind/name.
func (r *ConnectionReconciler) users(ctx context.Context, conn *centaurv1alpha1.Connection) ([]string, error) {
	var out []string
	for _, d := range r.Dependents {
		list := d.List.DeepCopyObject().(ctrlclient.ObjectList)
		if err := r.List(ctx, list, ctrlclient.InNamespace(conn.Namespace),
			ctrlclient.MatchingFields{skeleton.ConnectionRefField: conn.Name}); err != nil {
			return nil, err
		}
		gvk, err := r.GroupVersionKindFor(d.Object)
		if err != nil {
			return nil, err
		}
		if err := meta.EachListItem(list, func(o runtime.Object) error {
			out = append(out, gvk.Kind+"/"+o.(ctrlclient.Object).GetName())
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *ConnectionReconciler) SetupWithManager(mgr ctrl.Manager) error {
	ctx := context.Background()
	if err := mgr.GetFieldIndexer().IndexField(ctx, &centaurv1alpha1.Connection{}, apiKeySecretField,
		func(o ctrlclient.Object) []string {
			return []string{o.(*centaurv1alpha1.Connection).Spec.APIKeySecretRef.Name}
		}); err != nil {
		return err
	}
	b := ctrl.NewControllerManagedBy(mgr).
		For(&centaurv1alpha1.Connection{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		WatchesMetadata(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(r.connectionsForSecret)).
		Named("connection")
	for _, d := range r.Dependents {
		b = b.Watches(d.Object, handler.EnqueueRequestsFromMapFunc(connectionOf))
	}
	return b.Complete(r)
}

func (r *ConnectionReconciler) connectionsForSecret(ctx context.Context, o ctrlclient.Object) []reconcile.Request {
	list := &centaurv1alpha1.ConnectionList{}
	if err := r.List(ctx, list, ctrlclient.InNamespace(o.GetNamespace()),
		ctrlclient.MatchingFields{apiKeySecretField: o.GetName()}); err != nil {
		return nil
	}
	reqs := make([]reconcile.Request, 0, len(list.Items))
	for _, c := range list.Items {
		reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: c.Namespace, Name: c.Name}})
	}
	return reqs
}

func connectionOf(_ context.Context, o ctrlclient.Object) []reconcile.Request {
	u, ok := o.(skeleton.ConnectionUser)
	if !ok {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: o.GetNamespace(), Name: u.GetConnectionName()}}}
}
