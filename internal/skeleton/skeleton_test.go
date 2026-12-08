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
	"maps"
	"testing"
	"time"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

func TestJitter(t *testing.T) {
	for range 1000 {
		if d := Jitter(10 * time.Minute); d < 9*time.Minute || d > 11*time.Minute {
			t.Fatalf("Jitter(10m) = %s, want within ±10%%", d)
		}
	}
}

func TestClassify(t *testing.T) {
	for _, tc := range []struct {
		err      error
		reason   string
		terminal bool
	}{
		{&client.APIError{StatusCode: 401}, centaurv1alpha1.ReasonUnauthorized, true},
		{&client.APIError{StatusCode: 403}, centaurv1alpha1.ReasonUnauthorized, true},
		{&client.APIError{StatusCode: 422}, centaurv1alpha1.ReasonInvalidSpec, true},
		{fmt.Errorf("wrapped: %w", &client.APIError{StatusCode: 400}), centaurv1alpha1.ReasonInvalidSpec, true},
		{&client.APIError{StatusCode: 500}, centaurv1alpha1.ReasonAPIError, false},
		{&client.APIError{StatusCode: 404}, centaurv1alpha1.ReasonAPIError, false},
		{errors.New("dial tcp: refused"), centaurv1alpha1.ReasonAPIError, false},
		{Terminal(centaurv1alpha1.ReasonConflict, "x"), centaurv1alpha1.ReasonConflict, true},
		{Transient(centaurv1alpha1.ReasonReferenceNotFound, "x"), centaurv1alpha1.ReasonReferenceNotFound, false},
	} {
		e := Classify(tc.err)
		if e.Reason != tc.reason || e.Terminal != tc.terminal {
			t.Errorf("Classify(%v) = %s/%v, want %s/%v", tc.err, e.Reason, e.Terminal, tc.reason, tc.terminal)
		}
	}
}

func TestOwnerLabels(t *testing.T) {
	owner := OwnerLabels("prod", "ns", "r")
	user := map[string]string{"team": "a"}
	all := WithOwnerLabels(user, owner)
	want := map[string]string{"team": "a", OwnerLabel: "prod", ResourceLabel: "ns/r"}
	if !maps.Equal(all, want) {
		t.Errorf("WithOwnerLabels = %v, want %v", all, want)
	}
	if len(user) != 1 {
		t.Error("WithOwnerLabels modified its input")
	}
	if got := StripOwnerLabels(all); !maps.Equal(got, user) {
		t.Errorf("StripOwnerLabels = %v, want %v", got, user)
	}
}

func TestClusterOwnerID(t *testing.T) {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "1234"}}
	got, err := ClusterOwnerID(context.Background(), fake.NewClientBuilder().WithObjects(ns).Build())
	if err != nil || got != "cluster-1234" {
		t.Fatalf("ClusterOwnerID() = %q, %v", got, err)
	}
	if _, err := ClusterOwnerID(context.Background(), fake.NewClientBuilder().Build()); err == nil {
		t.Fatal("ClusterOwnerID() without kube-system succeeded")
	}
}

func TestCheckAdoption(t *testing.T) {
	ours := OwnerLabels("prod", "ns", "r")
	sibling := OwnerLabels("prod", "ns", "other")
	foreign := OwnerLabels("staging", "ns", "r")
	for _, tc := range []struct {
		policy centaurv1alpha1.AdoptionPolicy
		labels map[string]string
		reason string
	}{
		{centaurv1alpha1.AdoptionPolicyAlways, nil, ""},
		{centaurv1alpha1.AdoptionPolicyAlways, foreign, ""},
		{centaurv1alpha1.AdoptionPolicyIfOwned, ours, ""},
		{centaurv1alpha1.AdoptionPolicyIfOwned, sibling, centaurv1alpha1.ReasonConflict},
		{centaurv1alpha1.AdoptionPolicyIfOwned, foreign, centaurv1alpha1.ReasonAlreadyExists},
		{centaurv1alpha1.AdoptionPolicyIfOwned, nil, centaurv1alpha1.ReasonAlreadyExists},
		{centaurv1alpha1.AdoptionPolicyNever, ours, centaurv1alpha1.ReasonAlreadyExists},
	} {
		err := CheckAdoption(tc.policy, tc.labels, "prod", "ns", "r", "Role x")
		got := ""
		if err != nil {
			got = Classify(err).Reason
			if !Classify(err).Terminal {
				t.Errorf("%s %v: adoption refusal is not terminal", tc.policy, tc.labels)
			}
		}
		if got != tc.reason {
			t.Errorf("CheckAdoption(%s, %v) = %q, want %q", tc.policy, tc.labels, got, tc.reason)
		}
	}
}
