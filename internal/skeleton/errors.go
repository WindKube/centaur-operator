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
	"errors"
	"fmt"
	"net/http"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

// Error carries the Ready reason for a failed reconcile. Terminal errors set
// Ready=False and wait for the sync period or a spec change; transient ones
// are returned to controller-runtime for exponential backoff.
type Error struct {
	Reason   string
	Message  string
	Terminal bool
	Err      error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

// Terminal returns an error that won't get better by retrying, e.g. AlreadyExists.
func Terminal(reason, format string, args ...any) error {
	return &Error{Reason: reason, Message: fmt.Sprintf(format, args...), Terminal: true}
}

// Transient returns an error that is retried with backoff, e.g. ReferenceNotFound.
func Transient(reason, format string, args ...any) error {
	return &Error{Reason: reason, Message: fmt.Sprintf(format, args...)}
}

// Classify maps err to an *Error. Centaur 401/403 is Unauthorized and 400/422
// InvalidSpec (both terminal); every other failure is a transient APIError.
func Classify(err error) *Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	if apiErr, ok := errors.AsType[*client.APIError](err); ok {
		switch apiErr.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &Error{Reason: centaurv1alpha1.ReasonUnauthorized, Message: err.Error(), Terminal: true, Err: err}
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			return &Error{Reason: centaurv1alpha1.ReasonInvalidSpec, Message: err.Error(), Terminal: true, Err: err}
		}
	}
	return &Error{Reason: centaurv1alpha1.ReasonAPIError, Message: err.Error(), Err: err}
}
