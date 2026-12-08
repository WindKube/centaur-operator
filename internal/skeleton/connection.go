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

	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ConnectionRefField is the field index of every dependent kind on spec.connectionRef.name.
const ConnectionRefField = ".spec.connectionRef.name"

// ConnectionUser is a kind that references a Connection in its namespace.
type ConnectionUser interface {
	client.Object
	GetConnectionName() string
}

// Dependent registers a kind with the Connection controller: a Connection's
// finalizer is held while objects of any Dependent kind reference it.
type Dependent struct {
	Object ConnectionUser
	List   client.ObjectList
}

// IndexConnectionRef adds the ConnectionRefField index for obj's kind.
func IndexConnectionRef(ctx context.Context, indexer client.FieldIndexer, obj ConnectionUser) error {
	return indexer.IndexField(ctx, obj, ConnectionRefField, func(o client.Object) []string {
		return []string{o.(ConnectionUser).GetConnectionName()}
	})
}
