#!/usr/bin/env bash
# Usage: ensure-principal.sh <foreign-id>
# Creates the Centaur principal unless it exists, with the admin key from Secret
# centaur/centaur-api-key. Uses $CENTAUR_ENDPOINT, else port-forwards to svc/api-rs.
set -euo pipefail

kubectl=${KUBECTL:-kubectl}
foreign_id=$1
key=$($kubectl -n centaur get secret centaur-api-key -o 'jsonpath={.data.api-key}' | base64 -d)
out=$(mktemp)
pf=
trap 'rm -f "$out"; [ -z "$pf" ] || kill "$pf"' EXIT

endpoint=${CENTAUR_ENDPOINT:-}
if [ -z "$endpoint" ]; then
  $kubectl -n centaur port-forward svc/api-rs :8080 >"$out" &
  pf=$!
  for _ in $(seq 1 50); do
    port=$(sed -nE 's/^Forwarding from 127\.0\.0\.1:([0-9]+).*/\1/p' "$out")
    [ -n "$port" ] && break
    sleep 0.2
  done
  [ -n "${port:-}" ] || { echo "port-forward to svc/api-rs failed" >&2; exit 1; }
  endpoint=http://127.0.0.1:$port
fi

curl -sSf -o /dev/null -X PUT -H "Authorization: Bearer $key" -H 'Content-Type: application/json' \
  -d "{\"data\":{\"name\":\"$foreign_id\"}}" "$endpoint/api/v1/principals/$foreign_id"
