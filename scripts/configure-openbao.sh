#!/usr/bin/env bash
# Idempotent OpenBao setup: plugin registered, engine mounted, policy written,
# service token stored as a Kubernetes Secret. Never prints tokens.
set -euo pipefail

: "${KUBE_CONTEXT:?}" "${ROOT_TOKEN_FILE:?}"
NS_BAO=${NS_BAO:-openbao}
BAO_POD=${BAO_POD:-openbao-0}
NS_APP=${NS_APP:-aggregator}
MOUNT=${MOUNT:-oauth2}
POLICY_FILE=${POLICY_FILE:-deploy/openbao/aggregator-policy.hcl}
TOKEN_SECRET=${TOKEN_SECRET:-aggregator-openbao-token}
APP_DEPLOYMENT=${APP_DEPLOYMENT:-aggregator}

k() { kubectl --context "$KUBE_CONTEXT" "$@"; }
root_token=$(cat "$ROOT_TOKEN_FILE")
bao() {
  k exec -i -n "$NS_BAO" "$BAO_POD" -- \
    env BAO_ADDR=http://127.0.0.1:8200 BAO_TOKEN="$root_token" bao "$@"
}

echo "==> registering oauthapp plugin"
sha=$(k exec -n "$NS_BAO" "$BAO_POD" -- sha256sum /openbao/plugins/oauthapp | cut -d' ' -f1)
bao plugin register -sha256="$sha" secret oauthapp >/dev/null

echo "==> mounting oauthapp at ${MOUNT}/"
if bao secrets list -format=json | grep -q "\"${MOUNT}/\""; then
  echo "    already mounted"
else
  bao secrets enable -path="$MOUNT" oauthapp >/dev/null
fi

echo "==> writing aggregator policy"
bao policy write aggregator - <"$POLICY_FILE" >/dev/null

echo "==> ensuring service token secret ${NS_APP}/${TOKEN_SECRET}"
k create namespace "$NS_APP" --dry-run=client -o yaml | k apply -f - >/dev/null
existing=$(k get secret -n "$NS_APP" "$TOKEN_SECRET" -o jsonpath='{.data.token}' 2>/dev/null || true)
if [ -n "$existing" ] && bao token lookup "$(printf '%s' "$existing" | base64 -d)" >/dev/null 2>&1; then
  echo "    existing token is valid"
  exit 0
fi

# Dev mode loses tokens on restart, so a stale secret is replaced.
token=$(bao token create -policy=aggregator -period=24h -orphan \
          -display-name=aggregator -field=token)
k delete secret -n "$NS_APP" "$TOKEN_SECRET" --ignore-not-found >/dev/null
k create secret generic -n "$NS_APP" "$TOKEN_SECRET" --from-literal=token="$token" >/dev/null
unset token
echo "    new token stored"
if k get deployment -n "$NS_APP" "$APP_DEPLOYMENT" >/dev/null 2>&1; then
  k rollout restart deployment -n "$NS_APP" "$APP_DEPLOYMENT" >/dev/null
fi
