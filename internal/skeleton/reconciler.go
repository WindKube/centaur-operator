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
	"errors"
	"fmt"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/centaur"
)

// Object is a kind that manages one Centaur object.
type Object interface {
	ConnectionUser
	Managed() (*centaurv1alpha1.ManagedSpec, *centaurv1alpha1.ManagedStatus)
}

// Config is shared by every kind's reconciler.
type Config struct {
	Client                  ctrlclient.Client
	Clients                 *centaur.ClientCache
	Recorder                events.EventRecorder
	OwnerID                 string
	DefaultDeletionPolicy   centaurv1alpha1.DeletionPolicy
	MaxConcurrentReconciles int
}

// Kind describes one kind to the generic reconciler.
type Kind[T Object] struct {
	// Name is the lower-case controller name, e.g. "role".
	Name    string
	New     func() T
	NewList func() ctrlclient.ObjectList
	// NoFinalizer skips the finalizer and Delete: deleting the resource always orphans.
	NoFinalizer bool
	// DefaultAdoption applies when spec.adoptionPolicy is empty.
	DefaultAdoption centaurv1alpha1.AdoptionPolicy
	// Sync makes the Centaur object match the spec and sets status.id. Return
	// errors from Terminal/Transient; others go through Classify.
	Sync func(ctx context.Context, s *Scope[T]) error
	// Delete deletes the Centaur object status.id; a 404 counts as deleted.
	Delete func(ctx context.Context, s *Scope[T]) error
	// Watch adds watches and field indexes beyond For(kind) and the Connection watch.
	Watch func(mgr ctrl.Manager, b *builder.Builder) (*builder.Builder, error)
}

// Scope is what Sync and Delete get for one reconcile.
type Scope[T Object] struct {
	Obj        T
	Spec       *centaurv1alpha1.ManagedSpec
	Status     *centaurv1alpha1.ManagedStatus
	API        *client.Client
	Connection *centaurv1alpha1.Connection
	Kube       ctrlclient.Client
	// Adoption is the effective adoption policy.
	Adoption centaurv1alpha1.AdoptionPolicy

	cfg    *Config
	inSync bool
}

// Event reasons for writes; Warning ones are DriftCorrected and Recreated.
const (
	EventCreated           = "Created"
	EventUpdated           = "Updated"
	EventDeleted           = "Deleted"
	EventOrphaned          = "Orphaned"
	EventAdopted           = "Adopted"
	EventSecretValuePushed = "SecretValuePushed"
	EventDriftCorrected    = "DriftCorrected"
	EventRecreated         = "Recreated"
)

const (
	actionCreate = "Create"
	actionUpdate = "Update"
	actionDelete = "Delete"
)

var eventActions = map[string]string{
	EventCreated: actionCreate, EventRecreated: actionCreate,
	EventUpdated: actionUpdate, EventDriftCorrected: actionUpdate, EventAdopted: actionUpdate, EventSecretValuePushed: actionUpdate,
	EventDeleted: actionDelete, EventOrphaned: actionDelete,
}

// Event records a write. Call it once per API write, never per resync.
func (s *Scope[T]) Event(reason, format string, args ...any) {
	eventType := "Normal"
	if reason == EventDriftCorrected || reason == EventRecreated {
		eventType = "Warning"
	}
	action := eventActions[reason]
	if action == "" {
		action = "Reconcile"
	}
	s.cfg.Recorder.Eventf(s.Obj, nil, eventType, reason, action, format, args...)
}

// Updated records an update: DriftCorrected when the spec hasn't changed since
// the last successful sync (someone edited the object in Centaur), else Updated.
func (s *Scope[T]) Updated(format string, args ...any) {
	if s.inSync {
		s.Event(EventDriftCorrected, format, args...)
		return
	}
	s.Event(EventUpdated, format, args...)
}

// OwnerLabels are the ownership labels to stamp on a created object.
func (s *Scope[T]) OwnerLabels() map[string]string {
	return OwnerLabels(s.cfg.OwnerID, s.Obj.GetNamespace(), s.Obj.GetName())
}

// CheckAdoption applies the effective adoption policy to an existing object's labels.
func (s *Scope[T]) CheckAdoption(labels map[string]string, what string) error {
	return CheckAdoption(s.Adoption, labels, s.cfg.OwnerID, s.Obj.GetNamespace(), s.Obj.GetName(), what)
}

// ReadSecret reads key from a Secret in the resource's namespace, uncached, and
// returns the value and the Secret's resourceVersion. The Secret must be
// labelled centaur.SecretLabel=true: otherwise the error is a terminal
// SecretNotAllowed. A missing Secret or key is a transient SecretNotFound.
func (s *Scope[T]) ReadSecret(ctx context.Context, name, key string) ([]byte, string, error) {
	v, rv, err := centaur.ReadSecretKey(ctx, s.cfg.Clients.Secrets,
		types.NamespacedName{Namespace: s.Obj.GetNamespace(), Name: name}, key)
	var notFound *centaur.SecretNotFoundError
	var notAllowed *centaur.SecretNotAllowedError
	switch {
	case errors.As(err, &notFound):
		return nil, "", Transient(centaurv1alpha1.ReasonSecretNotFound, "%s", err.Error())
	case errors.As(err, &notAllowed):
		return nil, "", Terminal(centaurv1alpha1.ReasonSecretNotAllowed, "%s", err.Error())
	}
	return v, rv, err
}

// Setup registers the kind's controller.
func Setup[T Object](mgr ctrl.Manager, cfg *Config, kind Kind[T]) error {
	if err := IndexConnectionRef(context.Background(), mgr.GetFieldIndexer(), kind.New()); err != nil {
		return err
	}
	b := ctrl.NewControllerManagedBy(mgr).
		For(kind.New(), builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&centaurv1alpha1.Connection{}, EnqueueByIndex(mgr.GetClient(), kind.NewList(), ConnectionRefField),
			builder.WithPredicates(connectionReadyChanged)).
		WithOptions(controller.Options{MaxConcurrentReconciles: max(cfg.MaxConcurrentReconciles, 1)}).
		Named(kind.Name)
	if kind.Watch != nil {
		var err error
		if b, err = kind.Watch(mgr, b); err != nil {
			return err
		}
	}
	return b.Complete(&Reconciler[T]{cfg: cfg, kind: kind})
}

// Reconciler runs the shared reconcile flow for one kind.
type Reconciler[T Object] struct {
	cfg  *Config
	kind Kind[T]
}

func (r *Reconciler[T]) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	obj := r.kind.New()
	if err := r.cfg.Client.Get(ctx, req.NamespacedName, obj); err != nil {
		return ctrl.Result{}, ctrlclient.IgnoreNotFound(err)
	}
	if !obj.GetDeletionTimestamp().IsZero() {
		return ctrl.Result{}, r.delete(ctx, obj)
	}
	_, st := obj.Managed()
	if meta.FindStatusCondition(st.Conditions, centaurv1alpha1.ConditionReady) == nil {
		orig := obj.DeepCopyObject().(T)
		r.mark(obj, metav1.ConditionUnknown, centaurv1alpha1.ReasonReconciling, "Reconciling with Centaur")
		if err := PatchStatus(ctx, r.cfg.Client, obj, orig); err != nil {
			return ctrl.Result{}, err
		}
	}
	if !r.kind.NoFinalizer && controllerutil.AddFinalizer(obj, centaurv1alpha1.Finalizer) {
		if err := r.cfg.Client.Update(ctx, obj); err != nil {
			return ctrl.Result{}, err
		}
	}

	orig := obj.DeepCopyObject().(T)
	s, err := r.scope(ctx, obj, true)
	if err == nil {
		err = r.kind.Sync(ctx, s)
	}
	_, st = obj.Managed()
	st.ObservedGeneration = obj.GetGeneration()
	var conn *centaurv1alpha1.Connection
	if s != nil {
		conn = s.Connection
	}
	if err == nil {
		now := metav1.Now()
		st.LastSyncTime = &now
		r.mark(obj, metav1.ConditionTrue, centaurv1alpha1.ReasonReconciled, readyMessage(st.ID))
		if err := PatchStatus(ctx, r.cfg.Client, obj, orig); err != nil {
			return ctrl.Result{}, err
		}
		return Done(conn)
	}
	e := Classify(err)
	r.mark(obj, metav1.ConditionFalse, e.Reason, e.Message)
	if err := PatchStatus(ctx, r.cfg.Client, obj, orig); err != nil {
		return ctrl.Result{}, err
	}
	switch {
	case e.Reason == centaurv1alpha1.ReasonConnectionNotReady:
		return ctrl.Result{}, nil
	case e.Terminal:
		return Done(conn)
	default:
		return ctrl.Result{}, e
	}
}

func (r *Reconciler[T]) delete(ctx context.Context, obj T) error {
	if !controllerutil.ContainsFinalizer(obj, centaurv1alpha1.Finalizer) {
		return nil
	}
	spec, st := obj.Managed()
	policy := spec.DeletionPolicy
	if policy == "" {
		policy = r.cfg.DefaultDeletionPolicy
	}
	switch {
	case st.ID == "":
	case policy == centaurv1alpha1.DeletionPolicyOrphan:
		r.cfg.Recorder.Eventf(obj, nil, "Normal", EventOrphaned, actionDelete, "Left %s in Centaur (deletionPolicy Orphan)", st.ID)
	default:
		orig := obj.DeepCopyObject().(T)
		s, err := r.scope(ctx, obj, false)
		if err == nil {
			if err = r.kind.Delete(ctx, s); client.IsNotFound(err) {
				err = nil
			}
		}
		if err != nil {
			e := Classify(err)
			reason, msg := e.Reason, e.Message
			if reason == centaurv1alpha1.ReasonConnectionNotReady {
				reason = centaurv1alpha1.ReasonDeletionBlocked
				msg = fmt.Sprintf("Could not delete %s: %s. Set spec.deletionPolicy: Orphan to remove the resource without deleting it in Centaur", st.ID, msg)
			}
			r.mark(obj, metav1.ConditionFalse, reason, msg)
			if perr := PatchStatus(ctx, r.cfg.Client, obj, orig); perr != nil {
				return perr
			}
			if reason == centaurv1alpha1.ReasonDeletionBlocked {
				return nil
			}
			return e
		}
		r.cfg.Recorder.Eventf(obj, nil, "Normal", EventDeleted, actionDelete, "Deleted %s in Centaur", st.ID)
	}
	controllerutil.RemoveFinalizer(obj, centaurv1alpha1.Finalizer)
	return ctrlclient.IgnoreNotFound(r.cfg.Client.Update(ctx, obj))
}

// scope resolves the Connection and its client. Outside deletion the Connection
// must be Ready; during deletion a client is enough, so dependents can still be
// deleted while their Connection is being deleted too.
func (r *Reconciler[T]) scope(ctx context.Context, obj T, needReady bool) (*Scope[T], error) {
	spec, st := obj.Managed()
	adoption := spec.AdoptionPolicy
	if adoption == "" {
		adoption = r.kind.DefaultAdoption
	}
	ready := meta.FindStatusCondition(st.Conditions, centaurv1alpha1.ConditionReady)
	s := &Scope[T]{
		Obj: obj, Spec: spec, Status: st, Kube: r.cfg.Client, Adoption: adoption, cfg: r.cfg,
		inSync: ready != nil && ready.Status == metav1.ConditionTrue && ready.ObservedGeneration == obj.GetGeneration(),
	}

	name := obj.GetConnectionName()
	conn := &centaurv1alpha1.Connection{}
	if err := r.cfg.Client.Get(ctx, types.NamespacedName{Namespace: obj.GetNamespace(), Name: name}, conn); err != nil {
		if ctrlclient.IgnoreNotFound(err) == nil {
			return s, Terminal(centaurv1alpha1.ReasonConnectionNotReady, "Connection %q not found", name)
		}
		return s, err
	}
	s.Connection = conn
	if c := meta.FindStatusCondition(conn.Status.Conditions, centaurv1alpha1.ConditionReady); needReady &&
		(c == nil || c.Status != metav1.ConditionTrue || c.ObservedGeneration != conn.Generation) {
		msg := "not reconciled yet"
		if c != nil {
			msg = c.Message
		}
		return s, Terminal(centaurv1alpha1.ReasonConnectionNotReady, "Connection %q is not Ready: %s", name, msg)
	}
	api, err := r.cfg.Clients.Client(ctx, conn)
	if err != nil {
		return s, Terminal(centaurv1alpha1.ReasonConnectionNotReady, "Connection %q has no usable client: %v", name, err)
	}
	s.API = api
	return s, nil
}

func (r *Reconciler[T]) mark(obj T, status metav1.ConditionStatus, reason, msg string) {
	_, st := obj.Managed()
	MarkReady(r.cfg.Recorder, obj, &st.Conditions, status, reason, msg)
}

// connectionReadyChanged ignores Connection updates that only move lastSyncTime.
var connectionReadyChanged = predicate.Funcs{
	UpdateFunc: func(e event.UpdateEvent) bool {
		ready := func(o ctrlclient.Object) metav1.Condition {
			c := meta.FindStatusCondition(o.(*centaurv1alpha1.Connection).Status.Conditions, centaurv1alpha1.ConditionReady)
			if c == nil {
				return metav1.Condition{}
			}
			return metav1.Condition{Status: c.Status, Reason: c.Reason, ObservedGeneration: c.ObservedGeneration}
		}
		return e.ObjectOld.GetGeneration() != e.ObjectNew.GetGeneration() || ready(e.ObjectOld) != ready(e.ObjectNew)
	},
}

func readyMessage(id string) string {
	if id == "" {
		return "In sync with Centaur"
	}
	return fmt.Sprintf("Centaur object %s matches the spec", id)
}
