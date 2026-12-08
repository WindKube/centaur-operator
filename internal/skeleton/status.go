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
// Package skeleton holds the reconcile helpers shared by every Centaur kind.
package skeleton

import (
	"context"
	"math/rand/v2"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

// DefaultSyncPeriod applies when a Connection has no spec.syncPeriod; set from --sync-period.
var DefaultSyncPeriod = 10 * time.Minute

// Jitter spreads d by ±10% so resyncs of many objects don't line up.
func Jitter(d time.Duration) time.Duration {
	return d + time.Duration((rand.Float64()*0.2-0.1)*float64(d))
}

// SyncPeriod returns conn's jittered resync period.
func SyncPeriod(conn *centaurv1alpha1.Connection) time.Duration {
	if conn != nil && conn.Spec.SyncPeriod != nil && conn.Spec.SyncPeriod.Duration > 0 {
		return Jitter(conn.Spec.SyncPeriod.Duration)
	}
	return Jitter(DefaultSyncPeriod)
}

// MarkReady sets the Ready condition and, when it turns False with a new reason,
// emits a Warning event named after the reason (AlreadyExists is AdoptionRefused).
func MarkReady(rec events.EventRecorder, obj client.Object, conds *[]metav1.Condition,
	status metav1.ConditionStatus, reason, message string) {
	old := meta.FindStatusCondition(*conds, centaurv1alpha1.ConditionReady)
	changed := old == nil || old.Status != status || old.Reason != reason
	meta.SetStatusCondition(conds, metav1.Condition{
		Type:               centaurv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: obj.GetGeneration(),
	})
	if changed && status == metav1.ConditionFalse && reason != centaurv1alpha1.ReasonDeleting {
		eventReason := reason
		if reason == centaurv1alpha1.ReasonAlreadyExists {
			eventReason = "AdoptionRefused"
		}
		rec.Eventf(obj, nil, "Warning", eventReason, "Reconcile", "%s", message)
	}
}

// PatchStatus merge-patches obj's status against orig.
func PatchStatus(ctx context.Context, c client.Client, obj, orig client.Object) error {
	return client.IgnoreNotFound(c.Status().Patch(ctx, obj, client.MergeFrom(orig)))
}

// Done returns the result for a reconcile that should come back after the sync period.
func Done(conn *centaurv1alpha1.Connection) (ctrl.Result, error) {
	return ctrl.Result{RequeueAfter: SyncPeriod(conn)}, nil
}
