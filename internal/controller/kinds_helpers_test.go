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
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

func connectionRef() centaurv1alpha1.ManagedSpec {
	return centaurv1alpha1.ManagedSpec{ConnectionRef: centaurv1alpha1.ConnectionReference{Name: connectionName}}
}

// ready returns the Ready reason of a kind built on the skeleton.
func ready[T interface {
	client.Object
	Managed() (*centaurv1alpha1.ManagedSpec, *centaurv1alpha1.ManagedStatus)
}](obj T) func(Gomega) string {
	return readyReason(obj, func() []metav1.Condition {
		_, st := obj.Managed()
		return st.Conditions
	})
}
