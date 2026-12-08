#!/usr/bin/env bash
# Regenerates the chart's CRD and RBAC templates from config/ so they never drift from controller-gen output.
set -euo pipefail

chart=dist/chart/templates

rm -f "$chart"/crd/*.yaml
for f in config/crd/bases/*.yaml; do
  name="$(awk '/^  name: /{print $2; exit}' "$f")"
  {
    echo '{{- if .Values.crd.enabled }}'
    awk '
      /^---$/ { next }
      /^  annotations:$/ && !done {
        print
        print "    {{- if .Values.crd.keep }}"
        print "    \"helm.sh/resource-policy\": keep"
        print "    {{- end }}"
        done = 1
        next
      }
      { print }
    ' "$f"
    echo '{{- end }}'
  } > "$chart/crd/$name.yaml"
done

rbac_header() {
  cat <<EOF
apiVersion: rbac.authorization.k8s.io/v1
{{- if .Values.rbac.namespaced }}
kind: Role
{{- else }}
kind: ClusterRole
{{- end }}
metadata:
{{- if .Values.rbac.namespaced }}
  namespace: {{ .Release.Namespace }}
{{- end }}
EOF
}

{
  rbac_header
  echo '  name: {{ include "centaur-operator.resourceName" (dict "suffix" "manager-role" "context" $) }}'
  sed -n '/^rules:/,$p' config/rbac/role.yaml
} > "$chart/rbac/manager-role.yaml"

rm -f "$chart"/rbac/*-admin-role.yaml "$chart"/rbac/*-editor-role.yaml "$chart"/rbac/*-viewer-role.yaml
for f in config/rbac/*_admin_role.yaml config/rbac/*_editor_role.yaml config/rbac/*_viewer_role.yaml; do
  suffix="$(basename "$f" .yaml | tr _ -)"
  {
    echo '{{- if .Values.rbac.helpers.enabled }}'
    rbac_header
    cat <<EOF
  labels:
    app.kubernetes.io/managed-by: {{ .Release.Service }}
    app.kubernetes.io/name: {{ include "centaur-operator.name" . }}
    helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version | replace "+" "_" }}
    app.kubernetes.io/instance: {{ .Release.Name }}
  name: {{ include "centaur-operator.resourceName" (dict "suffix" "$suffix" "context" \$) }}
EOF
    sed -n '/^rules:/,$p' "$f"
    echo '{{- end }}'
  } > "$chart/rbac/$suffix.yaml"
done
