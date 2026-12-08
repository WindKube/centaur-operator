# centaur-operator - AI Agent Guide

## Taskfile, not Makefile

The kubebuilder Makefile is replaced by `Taskfile.yml` ([Task](https://taskfile.dev)); there is no Makefile. Wherever kubebuilder docs say `make <target>`, run `task <target>` (`docker-build` -> `docker:build`, `lint-fix` -> `lint:fix`, `setup-test-e2e`/`cleanup-test-e2e` -> `kind:up`/`kind:down`). `task --list` shows them all.

- Tool versions are the top-level `vars` in `Taskfile.yml`. Tools install into `./bin` as `<tool>-<version>`, so bumping a var installs the new version on the next run.
- `.custom-gcl.yml`'s `version` must equal `GOLANGCI_LINT_VERSION`: `golangci-lint custom` builds the version in that file, but the task looks for `bin/golangci-lint-<GOLANGCI_LINT_VERSION>`.
- golangci-lint v2.13.1 (the 4.16.0 scaffold pin) built with Go 1.27 fails typecheck on Ginkgo dot-imports (`undefined: GinkgoWriter`); v2.15.0 doesn't.
- `kubebuilder create api` / `create webhook` run `make generate` unless given `--make=false`: always pass it, then run `task manifests generate`. Don't use `create api --ssa`: it regex-edits the Makefile.
- `kubebuilder init` takes the project name from the directory unless given `--project-name centaur-operator`; a worktree dir name leaks into namespaces and resource names.
- `test/e2e` shells out to `task docker:build|install|deploy|undeploy|uninstall`, so Task must be on `PATH`. `task test-e2e` sets `CERT_MANAGER_INSTALL_SKIP=true` (no webhooks) and deletes the Kind cluster afterwards unless `KEEP_CLUSTER=1`. Kind does not run under rootless Docker without systemd `Delegate=yes`.
- The repository uses the SHA-256 git object format. `actions/checkout` below v7 can't fetch its refs (`couldn't find remote ref <64 hex>`), so keep checkout at v7+ in every workflow, including ones kubebuilder regenerates.
- `BOILERPLATE_YEAR` is pinned, not `date +%Y`: generated files carry the year, so a moving year would make `task verify` fail every January.
- `task verify` (CI) fails when `task manifests generate` or `go mod tidy` changes anything.

### Resolving kubebuilder autoupdate runs

`.github/workflows/auto_update.yml` runs `kubebuilder alpha update` weekly (kept on purpose). It is a 3-way merge against a fresh scaffold, which always contains a Makefile, so its branch usually has a modify/delete conflict on `Makefile`, and its post-merge `make manifests generate fmt vet lint-fix` step fails. To resolve its branch:

1. `git rm Makefile` (and any new workflow that calls `make`).
2. Port changed pins from the scaffold's Makefile (`CONTROLLER_TOOLS_VERSION`, `KUSTOMIZE_VERSION`, `GOLANGCI_LINT_VERSION`, ...) into the `Taskfile.yml` vars, plus `.custom-gcl.yml`, and any new or changed targets into tasks.
3. Run `task manifests generate fmt vet lint:fix`, then `task test` and `task verify`, and commit.

### e2e on Kind (Ginkgo + Chainsaw)

Both suites run against the same stack: `task centaur:up` applies `test/e2e/centaur/` (Postgres, api-rs, vendored Sandbox CRD) and stores an admin key in Secret `centaur/centaur-api-key` (key `api-key`). `task test-e2e` runs Ginkgo, `task test:chainsaw` runs `test/chainsaw/` after `task e2e:deploy`; CI runs each as an `e2e` matrix entry.

- api-rs exits at startup without a reachable Kubernetes API, and creates sandboxes in `SESSION_SANDBOX_K8S_NAMESPACE` (default `centaur-sandbox-e2e`, so set it). `/readyz` never turns 200 without workflow discovery: the probe is TCP.
- Console sign-in (`/login`, `/api/v1/console/api_keys`) only answers on `CENTAUR_CONSOLE_PUBLIC_URL`'s host and needs that exact `Origin`; `mint-api-key.sh` sends both headers and retries until sign-in returns 302.
- Task's shell (mvdan/sh) has no `kill` and `$!` is a job id, so anything that backgrounds a process (port-forward) lives in a bash script.
- Ginkgo shuffles top-level containers, so the operator is installed in `BeforeSuite`, not in a container's `BeforeAll`. `E2E_INSTALL` picks an entry of `installers` (`test/e2e/install_test.go`); a new install method is a map entry plus a CI matrix row.
- `test/e2e/samples` is `config/samples` with the Connection pointed at the in-cluster api-rs; the Samples spec waits for every sample to turn Ready. `kubectl wait` has no `-k`: pipe `kubectl kustomize` into `wait -f -`.
- Drift specs change the object through `pkg/client` and wait for `DriftCorrected`; their Connection sets `syncPeriod: 10s` (the minimum), since only the periodic resync notices drift.
- `kubectl get role/x` is the RBAC Role: use `roles.centaur.windkube.com/x`.
- `pkg/client` never creates principals; e2e seeds them with `PUT /api/v1/principals/{foreign_id}` (`{"data":{...}}`, an empty `data` is a 400): `ensurePrincipal` in Ginkgo, `test/e2e/centaur/ensure-principal.sh` in a Chainsaw `script` step. Principals can't be deleted, so give each scenario its own.
- Chainsaw doesn't retry an assertion whose JMESPath errors, so guard fields that start out null: `starts_with(id || '', 'role_')`.
- Chainsaw gets the key as `--set-string apiKey=...`; scenarios create Secret `centaur-api-key` in their ephemeral namespace from `($values.apiKey)` (`test/chainsaw/resources/api-key-secret.yaml`).
- Tools install with `GOTOOLCHAIN=auto`: kustomize v5.8.3 needs Go 1.27 while `go.mod` (and CI's setup-go, `GOTOOLCHAIN=local`) is on 1.26.
- golangci-lint skips `//go:build e2e` files; the scaffolded e2e code fails `lll`/`modernize` with `--build-tags e2e`.

### Helm chart

- `dist/chart` was generated once with `kubebuilder edit --plugins=helm/v2-alpha` and is now hand-owned. The plugin refuses to run without a Makefile (`make build-installer`, `make manifests`); a throwaway one that delegates to `task` works. Its `test-chart.yml` workflow and `PROJECT` entry were dropped, so `kubebuilder alpha update` leaves the chart alone.
- `hack/sync-chart.sh` (run by `task manifests`, so `task verify` catches drift) regenerates `templates/crd/*`, `templates/rbac/manager-role.yaml` and the `*-{admin,editor,viewer}-role.yaml` helpers from `config/`. Don't edit those by hand; everything else in the chart is. A new kind's CRD and helper roles show up on their own; a new manager flag needs a value plus an arg in `templates/manager/manager.yaml`. `rbac.namespaced` was removed: the manager's cache watches all namespaces, so a namespaced Role would leave every informer at 403.
- `ownerID` is required in the chart, while kustomize installs fall back to `cluster-<kube-system UID>`. That UID changes when the cluster is rebuilt, which breaks `IfOwned` re-adoption, so production installs set it explicitly.
- `tool:helm` downloads the release tarball and checks its sha256: `go install helm.sh/helm/v4/cmd/helm` takes ~4 minutes cold.

### Releases

- Release Drafter v7 keeps a draft `v$RESOLVED_VERSION` from conventional PR titles (`feat:`, `fix:`, `docs:`, `feat!:`); `skip-changelog` hides a PR. Its `change-template` variables are `$TITLE`, `$NUMBER`, `$AUTHOR`, `$AUTHORS`; the `$CHANGE_*` names are left unsubstituted. `$AUTHORS` also mentions commit co-authors (`@claude`), so the template uses `@$AUTHOR`.
- Publishing the draft runs `release.yml` (`release: published`; a release created with `GITHUB_TOKEN` wouldn't trigger it). It pushes `ghcr.io/windkube/centaur-operator:vX.Y.Z` and `:vX.Y` for amd64/arm64 with SBOM and `mode=max` provenance, signs the image by digest with keyless cosign, uploads `install.yaml` (image pinned as `vX.Y.Z@sha256:...`) and `crds.yaml` to the existing release, and pushes the chart as `oci://ghcr.io/windkube/charts/centaur-operator:X.Y.Z` (appVersion `vX.Y.Z`, so the chart's default image tag carries the `v`), signed by digest too. Verify with `cosign verify <ref> --certificate-identity-regexp 'https://github.com/WindKube/centaur-operator/.github/workflows/release.yml@.*' --certificate-oidc-issuer https://token.actions.githubusercontent.com`.
- The Dockerfile builder stage runs on `$BUILDPLATFORM` and cross-compiles with `GOARCH=$TARGETARCH`, and the final stage has no `RUN`, so nothing executes on the target platform and `release.yml` needs no QEMU. Add `docker/setup-qemu-action` if a `RUN` ever lands in the final stage.
- The first push creates the ghcr packages private: make `centaur-operator` and `charts/centaur-operator` public and link them to the repo once, in the org's package settings.
- `task helm:release` writes the pushed `ref@digest` to `dist/chart-ref` for cosign; `HELM_PUSH_ARGS=--plain-http` against a local `registry:2` is enough to try it.
- Renovate (`renovate.json`) covers Go modules, action digests, the api-rs tag in `test/e2e/centaur/kustomization.yaml` (kustomize manager, grouped with the provider module as `centaur`), and `# renovate:`-annotated `Taskfile.yml` vars incl. `KIND_NODE_IMAGE` (grouped with Kind). Annotate any new tool var the same way. Its regexes run without the multiline flag: anchor on `\n`, not `^`.
- Preview a draft from a branch with `gh workflow run release-drafter.yml --ref <branch> -f from=<tag> -f dry-run=true`; the config is read from that branch.

### Docs and the tested Centaur version

- The tested Centaur version is the provider module's `centaurtest.CentaurVersion` (envtest has no override). `task update-centaur VERSION=vYYYY.MM.N` moves the e2e api-rs tag, re-vendors the Sandbox CRD and rewrites the README "Tested against" panel; `TestCentaurVersionInSync` fails until all three match, so a Renovate PR bumping only the api-rs image stays red until the provider pins the same version.
- The README documents user-facing behaviour per kind (example, adoption default, semantics); a new kind adds its row to the Kinds table and a section, plus any new status reason to the reasons table. `docs/design.md` holds the why, `docs/argocd.md` the Argo CD health check (wildcard key `centaur.windkube.com_*`; tested with gopher-lua, Argo CD's interpreter).

## Controllers

- Every kind is namespaced, in category `centaur`, with a short name (`cconn`, `crole`, ...). Status is `observedGeneration`, `lastSyncTime` and one `Ready` condition whose reasons are the constants in `api/v1alpha1/conditions.go`; don't invent new ones.
- `task test` runs the envtest suite against a real Console: `internal/controller/suite_test.go` starts `centaurtest.Start` (provider's `pkg/centaurtest`, Docker) or uses `CENTAUR_ENDPOINT`/`CENTAUR_API_KEY`. Without Docker, specs that call `requireCentaur()` skip. The stack takes ~20s once images are pulled.
- `internal/centaur.ClientCache` keeps one client per Connection, rebuilt when the Connection's generation or its API key Secret's resourceVersion changes. The resourceVersion comes from the metadata cache (`WatchesMetadata` on Secrets, so list/watch on all Secrets but no data); the value is read uncached through `mgr.GetAPIReader()`. The token bucket (`spec.rateLimit`) is a `RoundTripper` and survives key rotation.
- The operator reads only Secrets labelled `centaur.windkube.com/secret: "true"` (`centaur.SecretMetadata` checks the label from the metadata cache, `centaur.ReadSecretKey` again on the uncached read): otherwise anyone who can create a Connection, or a StaticSecret with a `controlPlane` source, could have the operator send any Secret in the namespace to an endpoint they control. Missing label -> `SecretNotAllowed`. Use these two helpers for every Secret read.
- `--allowed-endpoints` (comma-separated URL prefixes, empty = any) restricts Connection endpoints; a prefix matches itself or anything under `prefix/`, never `prefix.evil.com`. Violations are `EndpointNotAllowed`. The API key client doesn't follow redirects.
- The Connection probe is `GET /roles/lookup/infra`, which api-rs recreates on every start, so only a 2xx is Ready. A 404 means the endpoint isn't a Console (wrong host, proxy default backend, missing path prefix): `InvalidSpec`. 401/403 is `Unauthorized`.
- A Connection keeps its finalizer while any kind listed in `controller.Dependents()` references it through the `.spec.connectionRef.name` field index; register every new kind there.
- `Connection.spec.syncPeriod` has no CRD default: unset falls back to `--sync-period` (10m, Helm `syncPeriod`). The API server stores structural defaults in the object, so Connections created while the CRD still defaulted it keep `syncPeriod: 10m`; `kubectl patch cconn/<name> --type json -p '[{"op":"remove","path":"/spec/syncPeriod"}]'` hands them to the flag.
- Gomega's default `Eventually` timeout is raised to 1m in the suite: the first reconcile waits for informer sync.

### Building a kind on the skeleton (`internal/skeleton`)

1. Types: embed `ManagedSpec` (`connectionRef`, `deletionPolicy`, `adoptionPolicy`) and `ManagedStatus` (`observedGeneration`, `id`, `lastSyncTime`, `conditions`) with `json:",inline"`, and implement `GetConnectionName() string` and `Managed() (*ManagedSpec, *ManagedStatus)` on the kind. Neither policy has a CRD default: `deletionPolicy` falls back to `--default-deletion-policy`, `adoptionPolicy` to `Kind.DefaultAdoption`.
2. Controller: a `skeleton.Kind[T]{Name, New, NewList, DefaultAdoption, Sync, Delete, Watch}` passed to `skeleton.Setup(mgr, cfg, kind)` from `controller.SetupKinds`, plus a `skeleton.Dependent` in `controller.Dependents()`. `NoFinalizer: true` makes deletion always orphan (PrincipalSandboxAccess).
3. The reconciler does the rest: `Ready=Unknown/Reconciling` on the first pass, the finalizer, Connection resolution (`ConnectionNotReady` until the Connection is Ready; waits for the Connection watch, no timer), status merge patch, `Ready=True/Reconciled` + `lastSyncTime` on success, `RequeueAfter` = the Connection's `syncPeriod` ±10%, Warning events when Ready turns False with a new reason, and deletion by policy (`Deleted`/`Orphaned` events; `DeletionBlocked` without a usable Connection). During deletion the Connection only needs a working client, not Ready, so a namespace teardown doesn't deadlock.
4. `Sync(ctx, s *Scope[T])` observes and writes through `s.API` and sets `s.Status.ID`. It calls `s.Event(skeleton.EventCreated|EventAdopted|EventRecreated|EventSecretValuePushed, ...)` once per write and `s.Updated(...)` for updates (it emits `DriftCorrected` instead of `Updated` when the spec hasn't changed since the last successful sync). Return `skeleton.Terminal(reason, ...)` for failures retrying won't fix (`AlreadyExists`, `Conflict`, `InvalidSpec`): they requeue at `syncPeriod`. `skeleton.Transient(reason, ...)` and any other error back off exponentially. Raw `*client.APIError`s are classified: 401/403 `Unauthorized`, 400/422 `InvalidSpec` (terminal), the rest `APIError`.
5. `Delete(ctx, s)` deletes `s.Status.ID`; a 404 is success. It is not called when `status.id` is empty or the policy is `Orphan`.
6. Ownership (labelled kinds): stamp `s.OwnerLabels()` on create (`skeleton.WithOwnerLabels`), compare with them included, and call `s.CheckAdoption(labels, "Role \"x\"")` before adopting an object found by foreignID. `IfOwned` adopts only `k8s.windkube.com/owner=<--owner-id>` + `k8s.windkube.com/resource=<ns>/<name>`; the same owner with another resource is `Conflict`. `--owner-id` defaults to `cluster-<kube-system namespace UID>` (`skeleton.ClusterOwnerID`): a shared constant default would let two clusters on default flags adopt each other's objects. Set it explicitly to keep ownership across a cluster rebuild. Kinds without labels pick `DefaultAdoption: Always` to adopt an identical existing object.
7. References: `skeleton.ResolveRef(ctx, s.Kube, ns, name, &v1alpha1.Role{})` returns a CR's `status.id` (`ReferenceNotFound`/`ReferenceNotReady`, transient); `skeleton.ResolveExisting(ctx, id, foreignID, what, reason, lookup)` takes an OID as is or looks a foreignID up (`ReferenceNotFound`, or `PrincipalNotFound` for principals). Register `skeleton.IndexField(mgr, &Kind{}, ".spec.x.roleRef.name", ...)` and `b.Watches(&v1alpha1.Role{}, skeleton.EnqueueByIndex(mgr.GetClient(), &KindList{}, field))` in `Kind.Watch` so a referent's change requeues its dependents.
8. Secrets: read every Secret value with `s.ReadSecret(ctx, name, key)` (uncached, returns the value and resourceVersion). It enforces the `centaur.windkube.com/secret: "true"` opt-in label (terminal `SecretNotAllowed`) and maps a missing Secret or key to a transient `SecretNotFound`. Watch Secrets with `builder.WatchesMetadata` plus a field index, as the Connection controller does; never cache Secret data.
9. Dependents only react to a Connection's Ready status/reason or generation changes, not to its `lastSyncTime` heartbeat.

### Role

- `Role` (`crole`) is the reference kind on the skeleton (`internal/controller/role_controller.go`): find by `status.id`, else look up by foreignID and adopt or create with `PUT /roles/{foreign_id}`, then compare `foreign_id`, `name` (null = "") and labels including the ownership labels, and `PUT` by OID only on a difference.
- CEL rejects foreignIDs `infra`, `infra-*` (api-rs rewrites that role on every start) and `role_*`, keeps foreignID immutable, and reserves the `k8s.windkube.com/` label prefix for ownership labels.
- `kubectl get role` is the RBAC Role: use `kubectl get crole`, `roles.centaur.windkube.com` or `kubectl get centaur`.
- Envtest Centaur specs use `syncPeriod: 10s` on the Connection so drift correction and out-of-band recreation show up within the `Eventually` window.

### StaticSecret

- `StaticSecret` (`csecret`) sends the full document on every `PUT` (omitted keys are cleared). Its `source` is a union (`env`, `awsSecretsManager`, `awsSSM`, `onePassword`, `onePasswordConnect`, `tokenBroker`, `controlPlane`) mapped to the API's `source_type` + `config` in `staticsecret_document.go`.
- CEL mirrors the provider's validators: exactly one of `injectConfig`/`replaceConfig` for `custom`; `github_token` allows no `injectConfig`, only the canonical `replaceConfig` and rules on `api.github.com`, `github.com`, `api.githubcopilot.com`; `rules: []` is rejected for `github_token` (the server only fills its defaults when no rules are sent). foreignIDs `infra-*` and `ssr_*` are rejected.
- The comparison fills the server's `github_token` defaults first (`withServerDefaults`: `GITHUB_TOKEN` in `Authorization`, `require: false`, three host rules), treats null and `[]` alike and compares source config values as strings, so resyncs don't flap. `TestStaticSecretMatches` covers it without a cluster.
- `controlPlane` values come only from an opted-in Secret (`s.ReadSecret`) and are pushed when its resourceVersion differs from `status.sourceSecretVersion` (`SecretValuePushed`). Value drift in Centaur is invisible: the API never returns it.
- A Go client drops `rules: []` (`omitempty`), so the CEL spec for it sends an unstructured object, as `kubectl apply` would.

### SecretGrant

- `SecretGrant` (`cgrant`) is one object per grantee (`roleRef` | `role{foreignID|id}`, including the api-rs-owned `infra` role | `principal{foreignID|id}`) with a `secrets[]` list. `status.id` is the grantee OID, so the skeleton runs `Delete` only once a grantee was resolved.
- Non-authoritative: it manages only the grants listed in `status.grants[]` (keyed by the spec entry, e.g. `staticSecretRef/token`, not by OID), so an entry whose reference can't be resolved keeps its grant, and removing an entry deletes only that grant. Grants made in the Console are never touched.
- `POST /grants` is idempotent upstream; the controller lists the grantee's grants first and adopts an identical one (`Adopted`, default `adoptionPolicy: Always`; `Never`/`IfOwned` refuse it with `AlreadyExists`, grants carry no ownership labels).
- Two objects claiming the same grantee/secret pair: the `.status.grants.claim` index (cluster-wide) finds the other claimant. An object that doesn't hold the claim yet yields with `Conflict` and never deletes the grant. Only when both hold it (simultaneous create) do age and namespace/name decide. `creationTimestamp` has second granularity, so never rank by age alone.
- `status.grants` is a list-map keyed by the entry key, so CEL rejects repeated `secrets` entries (a duplicate key would fail every status patch). Two different entries resolving to the same secret: the later one is `InvalidSpec`, and the removal loop never deletes a grant an in-spec entry still holds.
- Entry errors are aggregated (`entryErrors`): Ready carries the most urgent reason (a transient one wins over terminal ones) and `status.grantsReady` (`ready/total`) feeds the `GRANTS` printer column.
- A recreated Role or StaticSecret gets a new OID; the `roleRef`/`staticSecretRef` field indexes requeue the grant, which regrants and drops the old grant ID.

### RoleAssignment

- `RoleAssignment` (`cra`) is one object per principal with a `roles[]` list (`roleRef` | `role{foreignID|id}`), with the same non-authoritative list semantics as SecretGrant: `status.assignments[]` tracks what it manages (`managed`), `status.id` is the principal OID, `ROLES` shows `ready/total`.
- Principals are looked up (`GET /principals/lookup/{foreign_id}`), never created: a `PUT` by foreignID would upsert a placeholder. A missing principal is transient `PrincipalNotFound`, so the assignment converges once Centaur creates the principal on first use.
- Repeated `roles` entries are rejected by CEL; two entries resolving to the same role make the later one `InvalidSpec`, and an in-spec entry's role is never unassigned (as in SecretGrant).
- Every new principal already holds `infra`, so listing it adopts that assignment (default `adoptionPolicy: Always`). Removing the entry, or deleting the object with `deletionPolicy: Delete`, unassigns it, and that is permanent: defaults only apply when a principal is created.

### PrincipalSandboxAccess

- `PrincipalSandboxAccess` (`csba`) has no `ManagedSpec` policies (`Managed()` returns a fresh `ManagedSpec` with only `connectionRef`) and `NoFinalizer: true`: deletion always orphans, since the API can't tell what the Console defaults were.
- Only the set fields are compared and sent (`PUT` by OID); unset fields stay as the Console has them. The principal is looked up, never created (`PrincipalNotFound`, transient).
- `status.id` (the principal OID) is the claim, indexed as `.status.id`: it is set only after winning `claimant` and cleared on `Conflict`, otherwise the loser would hold the claim too and the two objects could swap owners.

## Project Structure

**Single-group layout (default):**
```
cmd/main.go                    Manager entry (registers controllers/webhooks)
api/<version>/*_types.go       CRD schemas (+kubebuilder markers)
api/<version>/zz_generated.*   Auto-generated (DO NOT EDIT)
internal/controller/*          Reconciliation logic
internal/webhook/*             Validation/defaulting (if present)
config/crd/bases/*             Generated CRDs (DO NOT EDIT)
config/rbac/role.yaml          Generated RBAC (DO NOT EDIT)
config/samples/*               Example CRs (edit these)
Taskfile.yml                   Build/test/deploy commands (no Makefile)
PROJECT                        Kubebuilder metadata Auto-generated (DO NOT EDIT)
```

**Multi-group layout** (for projects with multiple API groups):
```
api/<group>/<version>/*_types.go       CRD schemas by group
internal/controller/<group>/*          Controllers by group
internal/webhook/<group>/<version>/*   Webhooks by group and version (if present)
```

Multi-group layout organizes APIs by group name (e.g., `batch`, `apps`). Check the `PROJECT` file for `multigroup: true`.

**To convert to multi-group layout:**
1. Run: `kubebuilder edit --multigroup=true`
2. Move APIs: `mkdir -p api/<group> && mv api/<version> api/<group>/`
3. Move controllers: `mkdir -p internal/controller/<group> && mv internal/controller/*.go internal/controller/<group>/`
4. Move webhooks (if present): `mkdir -p internal/webhook/<group> && mv internal/webhook/<version> internal/webhook/<group>/`
5. Update import paths in all files
6. Fix `path` in `PROJECT` file for each resource
7. Update test suite CRD paths (add one more `..` to relative paths)

## Critical Rules

### Never Edit These (Auto-Generated)
- `config/crd/bases/*.yaml` - from `task manifests`
- `config/rbac/role.yaml` - from `task manifests`
- `config/webhook/manifests.yaml` - from `task manifests`
- `**/zz_generated.*.go` - from `task generate`
- `PROJECT` - from `kubebuilder [OPTIONS]`

### Never Remove Scaffold Markers
Do NOT delete `// +kubebuilder:scaffold:*` comments. CLI injects code at these markers.

### Keep Project Structure
Do not move files around. The CLI expects files in specific locations.

### Always Use CLI Commands
Always use `kubebuilder create api` and `kubebuilder create webhook` to scaffold. Do NOT create files manually.

### E2E Tests Require an Isolated Kind Cluster
The e2e tests are designed to validate the solution in an isolated environment (similar to GitHub Actions CI).
Ensure you run them against a dedicated [Kind](https://kind.sigs.k8s.io/) cluster (not your “real” dev/prod cluster).

## After Making Changes

**After editing `*_types.go` or markers:**
```
task manifests  # Regenerate CRDs/RBAC from markers
task generate   # Regenerate DeepCopy methods
```

**After editing `*.go` files:**
```
task lint:fix   # Auto-fix code style
task test       # Run unit tests
```

## CLI Commands Cheat Sheet

### Create API (your own types)
```bash
kubebuilder create api --make=false --group <group> --version <version> --kind <Kind>
```

### Deploy Image Plugin (scaffold to deploy/manage ANY container image)

Generate a controller that deploys and manages a container image (nginx, redis, memcached, your app, etc.):

```bash
# Example: deploying memcached
kubebuilder create api --make=false --group example.com --version v1alpha1 --kind Memcached \
  --image=memcached:alpine \
  --plugins=deploy-image.go.kubebuilder.io/v1-alpha
```

Scaffolds good-practice code: reconciliation logic, status conditions, finalizers, RBAC. Use as a reference implementation.


### Create Webhooks
```bash
# Validation + defaulting
kubebuilder create webhook --make=false --group <group> --version <version> --kind <Kind> \
  --defaulting --programmatic-validation

# Conversion webhook (for multi-version APIs)
kubebuilder create webhook --make=false --group <group> --version v1 --kind <Kind> \
  --conversion --spoke v2
```

### Controller for Core Kubernetes Types
```bash
# Watch Pods
kubebuilder create api --make=false --group core --version v1 --kind Pod \
  --controller=true --resource=false

# Watch Deployments
kubebuilder create api --make=false --group apps --version v1 --kind Deployment \
  --controller=true --resource=false
```

### Controller for External Types (e.g., from other operators)

Watch resources from external APIs (cert-manager, Argo CD, Istio, etc.):

```bash
# Example: watching cert-manager Certificate resources
kubebuilder create api --make=false \
  --group cert-manager --version v1 --kind Certificate \
  --controller=true --resource=false \
  --external-api-path=github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1 \
  --external-api-domain=io \
  --external-api-module=github.com/cert-manager/cert-manager
```

**Note:** Use `--external-api-module=<module>@<version>` only if you need a specific version. Otherwise, omit `@<version>` to use what's in go.mod.

### Webhook for External Types

```bash
# Example: validating external resources
kubebuilder create webhook --make=false \
  --group cert-manager --version v1 --kind Issuer \
  --defaulting \
  --external-api-path=github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1 \
  --external-api-domain=io \
  --external-api-module=github.com/cert-manager/cert-manager
```

## Testing & Development

```bash
task test              # Run unit tests (uses envtest: real K8s API + etcd)
task run               # Run locally (uses current kubeconfig context)
```

Tests use **Ginkgo + Gomega** (BDD style). Check `suite_test.go` for setup.

## Deployment Workflow

```bash
# 1. Regenerate manifests
task manifests generate

# 2. Build & deploy
export IMG=<registry>/<project>:tag
task docker:build docker:push IMG=$IMG  # Or: kind load docker-image $IMG --name <cluster>
task deploy IMG=$IMG

# 3. Test
kubectl apply -k config/samples/

# 4. Debug
kubectl logs -n <project>-system deployment/<project>-controller-manager -c manager -f
```

### API Design

**Key markers for** `api/<version>/*_types.go`:

```go
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"

// On fields:
// +kubebuilder:validation:Required
// +kubebuilder:validation:Minimum=1
// +kubebuilder:validation:MaxLength=100
// +kubebuilder:validation:Pattern="^[a-z]+$"
// +kubebuilder:default="value"
```

- **Use** `metav1.Condition` for status (not custom string fields)
- **Use predefined types**: `metav1.Time` instead of `string` for dates
- **Follow K8s API conventions**: Standard field names (`spec`, `status`, `metadata`)

### Controller Design

**RBAC markers in** `internal/controller/*_controller.go`:

```go
// +kubebuilder:rbac:groups=mygroup.example.com,resources=mykinds,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=mygroup.example.com,resources=mykinds/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=mygroup.example.com,resources=mykinds/finalizers,verbs=update
// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
```

**Implementation rules:**
- **Idempotent reconciliation**: Safe to run multiple times
- **Re-fetch before updates**: `r.Get(ctx, req.NamespacedName, obj)` before `r.Update` to avoid conflicts
- **Structured logging**: `log := log.FromContext(ctx); log.Info("msg", "key", val)`
- **Owner references**: Enable automatic garbage collection (`SetControllerReference`)
- **Watch secondary resources**: Use `.Owns()` or `.Watches()`, not just `RequeueAfter`
- **Finalizers**: Clean up external resources (buckets, VMs, DNS entries)

### Logging

**Follow Kubernetes logging message style guidelines:**

- Start from a capital letter
- Do not end the message with a period
- Active voice: subject present (`"Deployment could not create Pod"`) or omitted (`"Could not create Pod"`)
- Past tense: `"Could not delete Pod"` not `"Cannot delete Pod"`
- Specify object type: `"Deleted Pod"` not `"Deleted"`
- Balanced key-value pairs

```go
log.Info("Starting reconciliation")
log.Info("Created Deployment", "name", deploy.Name)
log.Error(err, "Failed to create Pod", "name", name)
```

**Reference:** https://github.com/kubernetes/community/blob/master/contributors/devel/sig-instrumentation/logging.md#message-style-guidelines

### Webhooks
- **Create all types together**: `--defaulting --programmatic-validation --conversion`
- **When`--force`is used**: Backup custom logic first, then restore after scaffolding
- **For multi-version APIs**: Use hub-and-spoke pattern (`--conversion --spoke v2`)
  - Hub version: Usually oldest stable version (v1)
  - Spoke versions: Newer versions that convert to/from hub (v2, v3)
  - Example: `--group crew --version v1 --kind Captain --conversion --spoke v2` (v1 is hub, v2 is spoke)

### Learning from Examples

The **deploy-image plugin** scaffolds a complete controller following good practices. Use it as a reference implementation:

```bash
kubebuilder create api --make=false --group example --version v1alpha1 --kind MyApp \
  --image=<your-image> --plugins=deploy-image.go.kubebuilder.io/v1-alpha
```

Generated code includes: status conditions (`metav1.Condition`), finalizers, owner references, events, idempotent reconciliation.

## Distribution Options

### Option 1: YAML Bundle (Kustomize)

```bash
# Generate dist/install.yaml from Kustomize manifests
task build-installer IMG=<registry>/<project>:tag
```

**Key points:**
- The `dist/install.yaml` is generated from Kustomize manifests (CRDs, RBAC, Deployment)
- Commit this file to your repository for easy distribution
- Users only need `kubectl` to install (no additional tools required)

**Example:** Users install with a single command:
```bash
kubectl apply -f https://raw.githubusercontent.com/<org>/<repo>/<tag>/dist/install.yaml
```

### Option 2: Helm Chart

`dist/chart` is installed with `task helm:deploy IMG=... HELM_ARGS="--set ownerID=<cluster>"`. See "Helm chart" above before touching it; don't re-run `kubebuilder edit --plugins=helm/v2-alpha`.

### Publish Container Image

```bash
export IMG=<registry>/<project>:<version>
task docker:build docker:push IMG=$IMG
```

## References

### Essential Reading
- **Kubebuilder Book**: https://book.kubebuilder.io (comprehensive guide)
- **controller-runtime FAQ**: https://github.com/kubernetes-sigs/controller-runtime/blob/main/FAQ.md (common patterns and questions)
- **Good Practices**: https://book.kubebuilder.io/reference/good-practices.html (why reconciliation is idempotent, status conditions, etc.)
- **Logging Conventions**: https://github.com/kubernetes/community/blob/master/contributors/devel/sig-instrumentation/logging.md#message-style-guidelines (message style, verbosity levels)

### API Design & Implementation
- **API Conventions**: https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md
- **Operator Pattern**: https://kubernetes.io/docs/concepts/extend-kubernetes/operator/
- **Markers Reference**: https://book.kubebuilder.io/reference/markers.html

### Tools & Libraries
- **controller-runtime**: https://github.com/kubernetes-sigs/controller-runtime
- **controller-tools**: https://github.com/kubernetes-sigs/controller-tools
- **Kubebuilder Repo**: https://github.com/kubernetes-sigs/kubebuilder
