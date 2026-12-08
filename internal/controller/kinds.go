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
	ctrl "sigs.k8s.io/controller-runtime"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
	"github.com/WindKube/centaur-operator/internal/skeleton"
)

// Dependents lists every kind that references a Connection. Add each new kind
// here and in SetupKinds.
func Dependents() []skeleton.Dependent {
	return []skeleton.Dependent{
		{Object: &centaurv1alpha1.Role{}, List: &centaurv1alpha1.RoleList{}},
		{Object: &centaurv1alpha1.StaticSecret{}, List: &centaurv1alpha1.StaticSecretList{}},
		{Object: &centaurv1alpha1.SecretGrant{}, List: &centaurv1alpha1.SecretGrantList{}},
		{Object: &centaurv1alpha1.RoleAssignment{}, List: &centaurv1alpha1.RoleAssignmentList{}},
		{Object: &centaurv1alpha1.PrincipalSandboxAccess{}, List: &centaurv1alpha1.PrincipalSandboxAccessList{}},
	}
}

// SetupKinds registers the controller of every kind built on the skeleton.
func SetupKinds(mgr ctrl.Manager, cfg *skeleton.Config) error {
	if err := skeleton.Setup(mgr, cfg, roleKind); err != nil {
		return err
	}
	if err := skeleton.Setup(mgr, cfg, staticSecretKind); err != nil {
		return err
	}
	if err := skeleton.Setup(mgr, cfg, secretGrantKind); err != nil {
		return err
	}
	if err := skeleton.Setup(mgr, cfg, roleAssignmentKind); err != nil {
		return err
	}
	return skeleton.Setup(mgr, cfg, principalSandboxAccessKind)
}
