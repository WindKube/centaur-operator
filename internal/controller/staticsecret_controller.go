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

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

// +kubebuilder:rbac:groups=centaur.windkube.com,resources=staticsecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=staticsecrets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=centaur.windkube.com,resources=staticsecrets/finalizers,verbs=update

const sourceSecretField = ".spec.source.controlPlane.valueFrom.secretKeyRef.name"

type staticSecretScope = skeleton.Scope[*centaurv1alpha1.StaticSecret]

var staticSecretKind = skeleton.Kind[*centaurv1alpha1.StaticSecret]{
	Name:            "staticsecret",
	New:             func() *centaurv1alpha1.StaticSecret { return &centaurv1alpha1.StaticSecret{} },
	NewList:         func() ctrlclient.ObjectList { return &centaurv1alpha1.StaticSecretList{} },
	DefaultAdoption: centaurv1alpha1.AdoptionPolicyIfOwned,
	Sync:            syncStaticSecret,
	Delete: func(ctx context.Context, s *staticSecretScope) error {
		return s.API.DeleteStaticSecret(ctx, s.Status.ID)
	},
	Watch: func(mgr ctrl.Manager, b *builder.Builder) (*builder.Builder, error) {
		err := skeleton.IndexField(mgr, &centaurv1alpha1.StaticSecret{}, sourceSecretField, func(s *centaurv1alpha1.StaticSecret) []string {
			if cp := s.Spec.Source.ControlPlane; cp != nil {
				return []string{cp.ValueFrom.SecretKeyRef.Name}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return b.WatchesMetadata(&corev1.Secret{},
			skeleton.EnqueueByIndex(mgr.GetClient(), &centaurv1alpha1.StaticSecretList{}, sourceSecretField)), nil
	},
}

func syncStaticSecret(ctx context.Context, s *staticSecretScope) error {
	obj, st := s.Obj, &s.Obj.Status
	fid := obj.Spec.ForeignID
	value, version, err := controlPlaneValue(ctx, s)
	if err != nil {
		return err
	}
	desired := staticSecretInput(&obj.Spec, skeleton.WithOwnerLabels(obj.Spec.Labels, s.OwnerLabels()), value)

	var observed *client.StaticSecret
	recreate := false
	if st.ID != "" {
		observed, err = s.API.GetStaticSecret(ctx, st.ID)
		switch {
		case client.IsNotFound(err):
			observed, recreate = nil, true
		case err != nil:
			return err
		}
	}
	adopted := false
	if observed == nil {
		existing, err := s.API.LookupStaticSecret(ctx, fid)
		switch {
		case err == nil:
			if err := s.CheckAdoption(existing.Labels, fmt.Sprintf("Static secret %q (%s)", fid, existing.ID)); err != nil {
				return err
			}
			observed, adopted = existing, true
		case !client.IsNotFound(err):
			return err
		}
	}

	if observed == nil {
		created, err := s.API.PutStaticSecret(ctx, fid, desired)
		if err != nil {
			return err
		}
		st.ID, st.SourceSecretVersion = created.ID, version
		if recreate {
			s.Event(skeleton.EventRecreated, "Recreated static secret %s, which was deleted in Centaur", created.ID)
		} else {
			s.Event(skeleton.EventCreated, "Created static secret %s", created.ID)
		}
		return nil
	}

	st.ID = observed.ID
	matches := staticSecretMatches(desired, observed)
	push := version != "" && version != st.SourceSecretVersion
	if matches && !push && !adopted {
		return nil
	}
	if _, err := s.API.PutStaticSecret(ctx, observed.ID, desired); err != nil {
		return err
	}
	st.SourceSecretVersion = version
	switch {
	case adopted:
		s.Event(skeleton.EventAdopted, "Adopted static secret %s", observed.ID)
	case !matches:
		s.Updated("Updated static secret %s", observed.ID)
	default:
		s.Event(skeleton.EventSecretValuePushed, "Pushed the value of Secret %q to static secret %s",
			obj.Spec.Source.ControlPlane.ValueFrom.SecretKeyRef.Name, observed.ID)
	}
	return nil
}

// controlPlaneValue reads the controlPlane value from an opted-in Secret, and
// the Secret's resourceVersion; both are empty for other sources.
func controlPlaneValue(ctx context.Context, s *staticSecretScope) (*string, string, error) {
	cp := s.Obj.Spec.Source.ControlPlane
	if cp == nil {
		return nil, "", nil
	}
	ref := cp.ValueFrom.SecretKeyRef
	v, version, err := s.ReadSecret(ctx, ref.Name, ref.Key)
	if err != nil {
		return nil, "", err
	}
	return new(string(v)), version, nil
}
