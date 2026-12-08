# centaur-operator

Kubernetes operator that manages [Centaur](https://github.com/paradigmxyz/centaur) Console objects (roles, static secrets, grants, role assignments, principal sandbox access) as custom resources, through the same bearer API as [terraform-provider-centaur](https://github.com/WindKube/terraform-provider-centaur). Pick one of the two per Centaur: they don't know about each other.

> [!IMPORTANT]
> Tested against Centaur [v2026.12.4](https://github.com/paradigmxyz/centaur/releases/tag/v2026.12.4).

Design and API notes: [docs/design.md](docs/design.md).

## Install

Helm (OCI):

```sh
helm install centaur-operator oci://ghcr.io/windkube/charts/centaur-operator \
  --version X.Y.Z --namespace centaur-operator-system --create-namespace \
  --set ownerID=prod-eu1
```

`ownerID` is required. It is stamped on every Centaur object the operator creates, and `adoptionPolicy: IfOwned` re-adopts only objects carrying it, so pick one per cluster and keep it when the cluster is rebuilt. Other values: `allowedEndpoints`, `defaultDeletionPolicy`, `syncPeriod`, `maxConcurrentReconciles`, `manager.resources`, `metrics`, `prometheus.enabled` (ServiceMonitor); see [`dist/chart/values.yaml`](dist/chart/values.yaml).

Plain manifests (CRDs and the operator, image pinned by digest):

```sh
kubectl apply -f https://github.com/WindKube/centaur-operator/releases/download/vX.Y.Z/install.yaml
```

Without `--owner-id`, the operator uses `cluster-<kube-system namespace UID>`, which changes when the cluster is rebuilt; add `--owner-id=<name>` to the manager args with a kustomize patch for anything long-lived. `crds.yaml` on the release holds the CRDs alone.

Images and charts are signed with keyless cosign:

```sh
cosign verify ghcr.io/windkube/centaur-operator:vX.Y.Z \
  --certificate-identity-regexp 'https://github.com/WindKube/centaur-operator/.github/workflows/release.yml@.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Connect to a Console

Create an API key on the Console's API Keys page (it must belong to an active admin) and store it in a Secret labelled `centaur.windkube.com/secret: "true"`. The operator reads only labelled Secrets, so nobody can point a Connection at an arbitrary Secret and have its value sent to an endpoint they control.

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: centaur-api-key
  labels:
    centaur.windkube.com/secret: "true"
stringData:
  api-key: <key>
---
apiVersion: centaur.windkube.com/v1alpha1
kind: Connection
metadata:
  name: centaur
spec:
  endpoint: https://console.example.com
  apiKeySecretRef:
    name: centaur-api-key
    key: api-key
  # syncPeriod: 10m          # drift resync; defaults to the operator's --sync-period
  # rateLimit: {qps: 5, burst: 10}
```

The Connection is `Ready` once the Console answers with the key. Every other kind names it in `spec.connectionRef` and must live in the same namespace. Rotating the key is a Secret update; the operator picks it up without a restart.

> [!WARNING]
> Console API keys are admin keys. Anyone who can create these resources in a namespace with a Connection can do anything in that Centaur: grant RBAC on the kinds accordingly. `--allowed-endpoints` (Helm `allowedEndpoints`) limits which URLs a Connection may point at.

## Kinds

All kinds are namespaced, in category `centaur` (`kubectl get centaur`), and report a single `Ready` condition with a reason and message, plus `observedGeneration`, `status.id` (the Centaur OID) and `lastSyncTime`. References by name (`roleRef`, `staticSecretRef`) point at resources in the same namespace; `foreignID`/`id` point at objects that already exist in Centaur.

| Kind | Short name | Centaur object |
|---|---|---|
| `Connection` | `cconn` | none: endpoint, API key, resync period and rate limit for the other kinds |
| `Role` | `crole` | a role |
| `StaticSecret` | `csecret` | a credential the sandbox proxy injects into matching requests |
| `SecretGrant` | `cgrant` | grants of static secrets to one role or principal |
| `RoleAssignment` | `cra` | role assignments of one principal |
| `PrincipalSandboxAccess` | `csba` | sandbox access settings of one principal |

`kubectl get role` lists RBAC Roles: use `kubectl get crole` or `roles.centaur.windkube.com`. Samples for every kind are in [`config/samples`](config/samples).

### Role

```yaml
apiVersion: centaur.windkube.com/v1alpha1
kind: Role
metadata:
  name: platform
spec:
  connectionRef:
    name: centaur
  foreignID: platform   # immutable; infra, infra-* and role_* are rejected
  name: Platform team
  labels:
    team: platform
```

```console
$ kubectl get crole
NAME       FOREIGN-ID   ID              READY   REASON       AGE
platform   platform     role_01J...     True    Reconciled   2m
```

### StaticSecret

`kind: github_token` takes Centaur's defaults (the token in `Authorization` for the GitHub hosts); `custom` needs exactly one of `injectConfig` or `replaceConfig`. `source` names where the proxy gets the value: `env`, `awsSecretsManager`, `awsSSM`, `onePassword`, `onePasswordConnect`, `tokenBroker`, or `controlPlane`.

```yaml
apiVersion: centaur.windkube.com/v1alpha1
kind: StaticSecret
metadata:
  name: github-token
spec:
  connectionRef:
    name: centaur
  foreignID: github-token   # immutable; infra-* and ssr_* are rejected
  kind: github_token
  source:
    env:
      var: GITHUB_TOKEN
  rules:
    - host: api.github.com
    - host: github.com
```

With `controlPlane` the value is stored in Centaur, pushed from a Secret in the same namespace that carries the `centaur.windkube.com/secret: "true"` label. It is pushed again whenever the Secret changes (`SecretValuePushed` event). Centaur never returns the value, so a value changed in the Console isn't detected.

```yaml
spec:
  connectionRef:
    name: centaur
  foreignID: datadog-api-key
  injectConfig:
    header: DD-API-KEY
  source:
    controlPlane:
      valueFrom:
        secretKeyRef:
          name: datadog
          key: api-key
  rules:
    - host: api.datadoghq.com
```

### SecretGrant

One object per grantee (`roleRef`, `role` by `foreignID`/`id` including Centaur's `infra` role, or `principal`) with the secrets it gets. It manages only the grants it created or adopted (`status.grants`): grants made in the Console are left alone, and removing an entry deletes only that grant. Two objects claiming the same grantee and secret: the second gets `Conflict`.

```yaml
apiVersion: centaur.windkube.com/v1alpha1
kind: SecretGrant
metadata:
  name: infra
spec:
  connectionRef:
    name: centaur
  grantee:
    role:
      foreignID: infra
  secrets:
    - staticSecretRef:
        name: github-token
```

### RoleAssignment

One object per principal with its roles, with SecretGrant's list semantics. Principals are never created: until Centaur creates one (e.g. on the Slack channel's first use) the object waits in `PrincipalNotFound`. New principals already hold `infra`; listing it adopts that assignment, and unassigning it is permanent.

```yaml
apiVersion: centaur.windkube.com/v1alpha1
kind: RoleAssignment
metadata:
  name: platform-channel
spec:
  connectionRef:
    name: centaur
  principal:
    foreignID: slack-channel-C0123456789
  roles:
    - roleRef:
        name: platform
```

### PrincipalSandboxAccess

Sets `repoCache`, `observabilityEnabled`, `sessionsReadEnabled`, `workflowsReadEnabled` and `workflowsWriteEnabled` on an existing principal; unset fields are left alone. Deleting it never changes the principal. One object per principal: a second gets `Conflict`.

```yaml
apiVersion: centaur.windkube.com/v1alpha1
kind: PrincipalSandboxAccess
metadata:
  name: platform-channel
spec:
  connectionRef:
    name: centaur
  principal:
    foreignID: slack-channel-C0123456789
  repoCache: public
  workflowsReadEnabled: true
```

## Adoption and deletion

Each kind looks its object up by `foreignID` before creating it. What happens when it already exists in Centaur is `spec.adoptionPolicy`:

| `adoptionPolicy` | Existing object |
|---|---|
| `IfOwned` (default for Role and StaticSecret) | Adopted only if its Centaur labels say this operator created it for this resource (`k8s.windkube.com/owner: <ownerID>`, `k8s.windkube.com/resource: <namespace>/<name>`). Owned by another resource of the same operator: `Conflict`. Otherwise `AlreadyExists`. |
| `Never` | `AlreadyExists`. |
| `Always` (default for SecretGrant and RoleAssignment) | Adopted (the `terraform import` equivalent). Grants and assignments have no labels to tell owners apart, so they adopt an identical existing one. |

The operator stamps the two ownership labels on every object it creates; they are compared like the other labels, so removing them in the Console is drift and they are written back. PrincipalSandboxAccess has neither policy: it only ever updates an existing principal.

`spec.deletionPolicy` decides what deleting the resource does:

| `deletionPolicy` | On delete |
|---|---|
| `Delete` (default, or the operator's `--default-deletion-policy`) | Deletes the Centaur object (already gone is fine). |
| `Orphan` | Leaves it in Centaur. |

Every kind keeps a finalizer whatever the policy, so the policy can be changed right up to deletion. If the Connection can't reach the Console the finalizer waits (`DeletionBlocked`); `kubectl patch crole/platform --type merge -p '{"spec":{"deletionPolicy":"Orphan"}}'` releases it. A Connection keeps its own finalizer while anything still references it, so deleting a namespace removes the dependents first.

Drift: every `syncPeriod` (±10%) the operator re-reads each object and writes it back if someone changed it in the Console (`DriftCorrected` event). An object deleted out of band is recreated (`Recreated`).

Rebuilding a cluster: reinstall with the same `ownerID` and re-apply the resources. Labelled objects are re-adopted under `IfOwned`; the status starts empty and fills in on the first reconcile.

## Status reasons

| Reason | Meaning |
|---|---|
| `Reconciled` | Matches the spec as of `lastSyncTime`. |
| `Reconciling` | First pass. |
| `ConnectionNotReady` | The Connection isn't Ready; retried when it is. |
| `ReferenceNotFound`, `ReferenceNotReady`, `PrincipalNotFound` | A referenced resource or principal doesn't exist or has no ID yet; retried with backoff. |
| `SecretNotFound` | The Secret or key is missing; retried. |
| `SecretNotAllowed` | The Secret lacks the `centaur.windkube.com/secret: "true"` label. |
| `EndpointNotAllowed` | The endpoint isn't under `--allowed-endpoints`. |
| `AlreadyExists`, `Conflict` | Adoption refused; see above. |
| `InvalidSpec` | Centaur rejected the object (the message carries its details), or the endpoint isn't a Console. |
| `Unauthorized` | The key was rejected (401/403). |
| `APIError` | Other API or network error; retried with backoff. |
| `Deleting`, `DeletionBlocked` | Finalizer running, or waiting for a usable Connection. |

`kubectl wait --for=condition=Ready crole/platform` works; for Argo CD add the [health check](docs/argocd.md).

## Development

Requires Go, Docker and [Task](https://taskfile.dev). Tools are installed into `./bin` on first use.

```sh
task --list          # all tasks
task build           # regenerate manifests and build bin/manager
task test            # unit and envtest tests (Centaur specs need Docker)
task lint            # golangci-lint
task test-e2e        # Ginkgo e2e tests on a throwaway Kind cluster (E2E_INSTALL=kustomize|helm)
task test:chainsaw   # Chainsaw e2e tests
task update-centaur VERSION=vYYYY.MM.N   # move the tested Centaur version
```

Contributor and agent notes: [AGENTS.md](AGENTS.md).
