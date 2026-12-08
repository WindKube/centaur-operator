#!/usr/bin/env bash
# Usage: mint-api-key.sh [endpoint]
# Signs in to the Console as the bootstrap admin and prints a new bearer API key.
# Without an endpoint it port-forwards to svc/api-rs in namespace centaur.
set -euo pipefail

kubectl=${KUBECTL:-kubectl}
public_url=http://console.centaur.test
secret() { $kubectl -n centaur get secret api-rs -o "jsonpath={.data.$1}" | base64 -d; }
email=$(secret CENTAUR_CONSOLE_INITIAL_USER_EMAIL)
password=$(secret CENTAUR_CONSOLE_INITIAL_USER_PASSWORD)
headers=$(mktemp)
pf=
trap 'rm -f "$headers"; [ -z "$pf" ] || kill "$pf"' EXIT

endpoint=${1:-}
if [ -z "$endpoint" ]; then
  port=${CENTAUR_LOCAL_PORT:-18080}
  $kubectl -n centaur port-forward svc/api-rs "$port:8080" >/dev/null &
  pf=$!
  endpoint=http://127.0.0.1:$port
fi

code=
for _ in $(seq 1 90); do
  code=$(curl -sS -o /dev/null -D "$headers" -w '%{http_code}' \
    -H "Host: ${public_url#http://}" -H "Origin: $public_url" \
    --data-urlencode "email=$email" --data-urlencode "password=$password" \
    "$endpoint/login" 2>/dev/null || true)
  [ "$code" = 302 ] && break
  sleep 2
done
[ "$code" = 302 ] || { echo "console sign-in: status $code" >&2; exit 1; }

cookies=$(grep -i '^set-cookie:' "$headers" | sed -E 's/^[^:]+: *([^;]+).*/\1/' | tr -d '\r' | paste -sd ';' -)
[ -n "$cookies" ] || { echo "console sign-in: no session cookie" >&2; exit 1; }

curl -sSf -H "Host: ${public_url#http://}" -H "Origin: $public_url" -H "Cookie: $cookies" \
  -H 'Content-Type: application/json' -d '{"data":{"name":"centaur-operator-e2e"}}' \
  "$endpoint/api/v1/console/api_keys" | jq -er .data.token
