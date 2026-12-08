# Design

centaur-operator manages Centaur Console objects through the bearer API (`/api/v1`), the same surface as [terraform-provider-centaur](https://github.com/WindKube/terraform-provider-centaur). The provider's `docs/design.md` and `AGENTS.md` are the API contract; this document covers what changes for a controller. Contributor gotchas live in [AGENTS.md](../AGENTS.md).

## Decisions

| Topic | Decision |
|---|---|
| Operator vs Terraform | Users pick one per Centaur. No cross-tool conflict detection. |
| API client | The provider's `pkg/client`, and `pkg/centaurtest` for the test stack, imported as `github.com/WindKube/terraform-provider-centaur`. One copy of the API gotchas. |
| Kind names | Bare kind names with short names (`cconn`, `csecret`, `crole`, `cgrant`, `cra`, `csba`) and category `centaur`. Prefixes would stutter with the group. |
| Scope | Namespaced `Connection` only; a `ClusterConnection` can come later. An operator-wide connection would hide who can act as a Centaur admin. |
| Status | One `Ready` condition with a fixed reason vocabulary (`api/v1alpha1/conditions.go`), `observedGeneration`, `id`, `lastSyncTime`. Writes are synchronous, so a separate `Synced` condition would mirror `Ready`. |
| Adoption | `IfOwned` by default for labelled kinds (Role, StaticSecret); grants and assignments have no labels and adopt an identical existing object (`Always`). `Always` per resource is the import path. |
| Deletion | `Delete` by default, `Orphan` per resource or operator-wide (`--default-deletion-policy`). PrincipalSandboxAccess always orphans. |
| Resync | Per Connection (`spec.syncPeriod`), falling back to `--sync-period` (10m). |
| Security | The operator reads only Secrets labelled `centaur.windkube.com/secret: "true"`; optional `--allowed-endpoints`. |
| Packaging | `install.yaml` and a Helm chart (helm/v2-alpha generated once, then hand-owned) on `oci://ghcr.io/windkube/charts`; e2e installs both ways. |
| Tooling | Taskfile, no Makefile. The kubebuilder autoupdate workflow stays and its PRs re-delete the Makefile. |

## Kinds

| Kind | Centaur object | Shape |
|---|---|---|
| `Connection` | none | `endpoint`, `apiKeySecretRef`, `syncPeriod`, `rateLimit{qps,burst}` (default 5/10). Probe `GET /roles/lookup/infra` (api-rs recreates `infra` on every start): 2xx is Ready, 404 means the endpoint isn't a Console. |
| `Role` | role `role_` | `foreignID` (immutable; not `infra`, `infra-*`, `role_*`), `name`, `labels`. |
| `StaticSecret` | static secret `ssr_` | `foreignID`, `name`, `description`, `labels`, `kind` (`custom`/`github_token`), `injectConfig`/`replaceConfig`, `rules[]`, and a `source` union (`env`, `awsSecretsManager`, `awsSSM`, `onePassword`, `onePasswordConnect`, `tokenBroker`, `controlPlane.valueFrom.secretKeyRef`). Full-document PUT; github_token server defaults are filled in before comparing so resyncs don't flap. |
| `SecretGrant` | grants `grant_` | One per grantee (`roleRef`, `role{foreignID\|id}` incl. `infra`, or `principal{foreignID\|id}`) with `secrets[]`. Non-authoritative: manages only the grants in `status.grants[]`; overlapping objects get `Conflict`. |
| `RoleAssignment` | principal role assignments | One per principal with `roles[]`, same list semantics. Principals are looked up, never created. |
| `PrincipalSandboxAccess` | 5 fields on a principal | Only set fields are sent (PUT by OID). No finalizer; a second object for the same principal gets `Conflict`. |

There is no `Principal` kind: Centaur creates principals on first use, and a PUT by foreign_id would create placeholders. A missing principal is `PrincipalNotFound`, retried with backoff, so a grant for a Slack channel converges once the channel is first used.

Secret values only come from Kubernetes Secrets in the same namespace (`controlPlane`); there is no inline value field. The API never returns values, so value drift in Centaur is invisible; the operator records the Secret's resourceVersion in `status.sourceSecretVersion` and re-pushes when it changes.

CEL (validated by the API server, tested in envtest) mirrors the provider's validators, so mistakes fail at `kubectl apply`: foreignID patterns and reserved prefixes, immutability, unions with exactly one member, the github_token constraints, and a `MaxLength`/`MaxItems` on everything so CEL cost estimation accepts the CRDs.

## Reconcile loop

Shared by every kind in `internal/skeleton`:

1. Get the resource. Being deleted: run the deletion path.
2. Ensure the finalizer `centaur.windkube.com/finalizer` regardless of `deletionPolicy`, so the policy can be flipped right before deletion.
3. Resolve `connectionRef` to a client, cached per Connection generation and API key Secret resourceVersion. Not Ready: `ConnectionNotReady`, retried on the Connection's change (watch), not a timer.
4. Resolve references (CRs in the same namespace by name via field indexes, or `foreignID`/`id`). Missing: `ReferenceNotFound`/`ReferenceNotReady`, backoff.
5. Observe by `status.id`, else look up by foreignID and apply the adoption policy; a 404 on `status.id` recreates (`Recreated`).
6. Compare desired with observed (normalised; ownership labels included) and write only on a difference.
7. Patch status with a merge patch; events only on writes and transitions.
8. Requeue after the Connection's `syncPeriod` ±10%. Terminal reasons (`AlreadyExists`, `Conflict`, `InvalidSpec`, `Unauthorized`, `SecretNotAllowed`) wait for that period; transient errors back off exponentially.

Watches: each kind with `GenerationChangedPredicate` (status writes don't retrigger); Connections mapped to dependents through the `.spec.connectionRef.name` index, reacting only to Ready/reason/generation changes, not the `lastSyncTime` heartbeat; Roles and StaticSecrets mapped to grants and assignments so a recreated referent (new OID) re-points them; Secrets metadata-only.

Load: `--max-concurrent-reconciles` (2) per kind and a token bucket per Connection. Centaur's console API has no rate limiting of its own.

## Ownership

Labelled kinds carry `k8s.windkube.com/owner: <ownerID>` and `k8s.windkube.com/resource: <namespace>/<name>` in Centaur. `IfOwned` adopts exact matches only; the same owner with another resource is `Conflict`; anything else is `AlreadyExists`. The labels are compared like user labels, so removing them in the Console is drift. `ownerID` must survive a cluster rebuild, hence an explicit Helm value; the `cluster-<kube-system UID>` fallback for kustomize installs changes on a rebuild.

## Deletion

`Delete` calls the delete endpoint (404 is done); `Orphan` only drops the finalizer. Without a usable Connection the finalizer waits (`DeletionBlocked`) and `deletionPolicy: Orphan` is the escape. During deletion the Connection only needs a working client, not Ready. The Connection holds its own finalizer while dependents exist, which prevents the usual namespace-teardown deadlock; a deleted API key Secret is the remaining hole.

## Security

- Console API keys are admin keys: anyone who can create these resources next to a Connection is a Centaur admin. That is inherent to the API.
- Only labelled Secrets are read (`centaur.SecretMetadata` against the metadata cache, `centaur.ReadSecretKey` again on the uncached read), so a Connection or StaticSecret can't exfiltrate an arbitrary Secret to an endpoint its author controls.
- `--allowed-endpoints` restricts Connection endpoints by URL prefix; the API client doesn't follow redirects.
- Secret data is never cached: the informer is metadata-only and values are read through `mgr.GetAPIReader()`.

## Testing

1. Unit tests for mapping, normalisation, classification and the client cache.
2. envtest plus a real Console (`task test`): `pkg/centaurtest` starts Postgres, a control-plane k3s with the Sandbox CRD and api-rs in Docker; controllers run in-process against both. Lifecycle, drift, adoption, recreation, rotation and CEL negative tables live here. `CENTAUR_ENDPOINT`/`CENTAUR_API_KEY` switch to an existing Console; without Docker the Centaur specs skip.
3. e2e on Kind: a minimal Centaur stack (`test/e2e/centaur`), the operator installed with kustomize or Helm, Ginkgo for Centaur-side assertions and Chainsaw for declarative scenarios. It proves packaging, not reconcile logic.

The tested Centaur version is the provider module's `centaurtest.CentaurVersion`; `task update-centaur` moves the e2e image, Sandbox CRD and README to match, and a unit test fails if they disagree.

## Release

Publishing the Release Drafter draft runs `release.yml`: multi-arch image with SBOM and provenance, keyless cosign signatures by digest, `install.yaml` pinned by digest and `crds.yaml` on the release, chart on `oci://ghcr.io/windkube/charts`. Renovate tracks Go modules, action digests, the Centaur image and the Kind node image.

## Risks

- Centaur ships daily with no API versioning beyond `/api/v1`. Mitigation: pinned baseline, lenient decoding, comparison limited to managed fields, the full envtest suite against real Centaur on every PR.
- Two writers (two clusters, or the operator and the Console) fight silently on every resync; ownership labels expose it for labelled kinds only.
- foreign_ids are global per Centaur while names are per namespace: two namespaces claiming the same foreignID get `AlreadyExists`/`Conflict`. Prefix foreignIDs with the namespace by convention.
- Removing a principal's default `infra` assignment is permanent: defaults only apply when the principal is created.
- api-rs in Kind depends on undocumented startup behaviour; the envtest tier catches breakage first.
