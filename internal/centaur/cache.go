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
// Package centaur builds rate-limited Centaur API clients for Connections.
package centaur

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	"golang.org/x/time/rate"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	centaurv1alpha1 "github.com/WindKube/centaur-operator/api/v1alpha1"
)

const userAgent = "centaur-operator"

// InvalidConfigError means the Connection's endpoint or API key is unusable.
type InvalidConfigError struct{ Err error }

func (e *InvalidConfigError) Error() string { return e.Err.Error() }

// ClientCache keeps one client per Connection, rebuilt when the Connection's
// generation or its API key Secret's resourceVersion changes. The rate limiter
// survives rebuilds unless spec.rateLimit changes.
type ClientCache struct {
	// Metadata reads the Secret's resourceVersion from the metadata cache.
	Metadata ctrlclient.Reader
	// Secrets reads the Secret value uncached, so no Secret data is cached cluster-wide.
	Secrets ctrlclient.Reader
	// AllowedEndpoints are the URL prefixes Connections may use; empty allows any.
	AllowedEndpoints []string

	mu      sync.Mutex
	entries map[types.NamespacedName]*entry
}

type entry struct {
	generation int64
	secretRV   string
	qps, burst int32
	limiter    *rate.Limiter
	client     *client.Client
}

// Client returns the cached client for conn, building it when needed.
func (c *ClientCache) Client(ctx context.Context, conn *centaurv1alpha1.Connection) (*client.Client, error) {
	key := types.NamespacedName{Namespace: conn.Namespace, Name: conn.Name}
	if !EndpointAllowed(conn.Spec.Endpoint, c.AllowedEndpoints) {
		return nil, &EndpointNotAllowedError{Endpoint: conn.Spec.Endpoint, Allowed: c.AllowedEndpoints}
	}
	ref := conn.Spec.APIKeySecretRef
	secretKey := types.NamespacedName{Namespace: conn.Namespace, Name: ref.Name}
	meta, err := SecretMetadata(ctx, c.Metadata, secretKey)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	e := c.entries[key]
	if e != nil && e.generation == conn.Generation && e.secretRV == meta.ResourceVersion {
		defer c.mu.Unlock()
		return e.client, nil
	}
	c.mu.Unlock()

	apiKey, secretRV, err := ReadSecretKey(ctx, c.Secrets, secretKey, ref.Key)
	if err != nil {
		return nil, err
	}

	qps, burst := rateLimit(conn)
	c.mu.Lock()
	defer c.mu.Unlock()
	e = c.entries[key]
	if e == nil || e.qps != qps || e.burst != burst {
		e = &entry{qps: qps, burst: burst, limiter: rate.NewLimiter(rate.Limit(qps), int(burst))}
	}
	cl, err := client.New(conn.Spec.Endpoint, string(apiKey),
		client.WithUserAgent(userAgent),
		client.WithHTTPClient(&http.Client{
			Timeout:       30 * time.Second,
			Transport:     &limitedTransport{limiter: e.limiter, next: http.DefaultTransport},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}))
	if err != nil {
		return nil, &InvalidConfigError{Err: err}
	}
	e.generation, e.secretRV, e.client = conn.Generation, secretRV, cl
	if c.entries == nil {
		c.entries = map[types.NamespacedName]*entry{}
	}
	c.entries[key] = e
	return cl, nil
}

// Forget drops the client of a deleted Connection.
func (c *ClientCache) Forget(key types.NamespacedName) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

func rateLimit(conn *centaurv1alpha1.Connection) (qps, burst int32) {
	qps, burst = 5, 10
	if rl := conn.Spec.RateLimit; rl != nil {
		if rl.QPS > 0 {
			qps = rl.QPS
		}
		if rl.Burst > 0 {
			burst = rl.Burst
		}
	}
	return qps, burst
}

type limitedTransport struct {
	limiter *rate.Limiter
	next    http.RoundTripper
}

func (t *limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.limiter.Wait(req.Context()); err != nil {
		return nil, err
	}
	return t.next.RoundTrip(req)
}
