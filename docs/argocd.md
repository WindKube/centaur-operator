# Argo CD health check

Argo CD doesn't know these kinds, so it reports them Healthy as soon as they exist. Add this to `argocd-cm` (or the Helm chart's `configs.cm`) to map the `Ready` condition to health: `True` is Healthy, waiting on a Connection, reference, principal or Secret is Progressing, and any other `False` reason (`InvalidSpec`, `AlreadyExists`, `Unauthorized`, ...) is Degraded with the condition's message.

```yaml
resource.customizations.health.centaur.windkube.com_*: |
  local waiting = {
    Reconciling = true, ConnectionNotReady = true, ReferenceNotFound = true,
    ReferenceNotReady = true, PrincipalNotFound = true, SecretNotFound = true, Deleting = true,
  }
  local hs = {status = "Progressing", message = "Waiting for the Ready condition"}
  if obj.status == nil or obj.status.conditions == nil then
    return hs
  end
  if obj.status.observedGeneration ~= nil and obj.status.observedGeneration < obj.metadata.generation then
    hs.message = "Waiting for the operator to observe generation " .. obj.metadata.generation
    return hs
  end
  for _, c in ipairs(obj.status.conditions) do
    if c.type == "Ready" then
      hs.message = c.message
      if c.status == "True" then
        hs.status = "Healthy"
      elseif c.status == "False" and not waiting[c.reason] then
        hs.status = "Degraded"
      end
      return hs
    end
  end
  return hs
```

The `centaur.windkube.com_*` key needs Argo CD 2.5 or later (wildcard health customizations).
