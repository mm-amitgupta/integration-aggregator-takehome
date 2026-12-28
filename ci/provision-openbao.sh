#!/usr/bin/env bash
set -euo pipefail
umask 077

readonly namespace="${OPENBAO_NAMESPACE:-openbao}"
readonly app_namespace="${APP_NAMESPACE:-integration-aggregator}"
readonly openbao_release="${OPENBAO_RELEASE:-openbao}"
readonly app_token_secret="${TOKEN_SECRET:-integration-aggregator-openbao}"
readonly kube_context="${KUBE_CONTEXT:-minikube}"
readonly minikube_profile="${MINIKUBE_PROFILE:-minikube}"
readonly plugin_image='ghcr.io/openbao/openbao-plugin-secrets-oauthapp:v3.4.3@sha256:34dc0981da7ed95a8da79e6251d06cdbd6edecdb9e7bd33904c088e19ec6996c'
readonly image_tag='quay.io/integration-aggregator-openbao-ci:2.7.4'
readonly work_dir="$(mktemp -d)"
token_file="$(mktemp)"
container_id=''
cleanup() {
  if [[ -n "$container_id" ]]; then
    docker rm "$container_id" >/dev/null 2>&1 || true
  fi
  rm -rf "$work_dir"
  rm -f "$token_file"
}
trap cleanup EXIT

node_arch="$(kubectl --context "$kube_context" get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}')"
case "$node_arch" in
  amd64|arm64) ;;
  *) echo "unsupported Minikube node architecture: $node_arch" >&2; exit 1 ;;
esac
plugin_platform="linux/$node_arch"

docker pull --platform "$plugin_platform" "$plugin_image"
entrypoint="$(docker image inspect "$plugin_image" --format '{{json .Config.Entrypoint}}' | jq -r '.[0] // empty')"
if [[ -z "$entrypoint" || "$entrypoint" != /* ]]; then
  echo 'oauthapp OCI image did not declare an absolute plugin entrypoint' >&2
  exit 1
fi
container_id="$(docker create --platform "$plugin_platform" "$plugin_image")"
docker cp "${container_id}:${entrypoint}" "$work_dir/oauthapp"
docker rm "$container_id" >/dev/null
container_id=''

cat >"$work_dir/Dockerfile" <<'DOCKERFILE'
FROM ghcr.io/openbao/openbao:2.7.4
RUN mkdir -p /openbao/plugins
COPY --chmod=0755 oauthapp /openbao/plugins/oauthapp
DOCKERFILE
docker build --platform "$plugin_platform" --tag "$image_tag" "$work_dir"
minikube image load --profile "$minikube_profile" "$image_tag"

helm repo add openbao https://openbao.github.io/openbao-helm --force-update
kubectl --context "$kube_context" create namespace "$namespace" --dry-run=client -o yaml | kubectl --context "$kube_context" apply -f -
kubectl --context "$kube_context" create namespace "$app_namespace" --dry-run=client -o yaml | kubectl --context "$kube_context" apply -f -
openbao_values_match() {
  local current_values
  current_values="$(helm get values "$openbao_release" --kube-context "$kube_context" --namespace "$namespace" --output json 2>/dev/null)" || return 1
  printf '%s' "$current_values" | jq -e '
    .injector.enabled == false and
    .server.dev.enabled == true and
    .server.image.repository == "integration-aggregator-openbao-ci" and
    .server.image.tag == "2.7.4" and
    .server.extraArgs == "-dev-plugin-dir=/openbao/plugins"
  ' >/dev/null
}
if openbao_values_match; then
  echo 'OpenBao Helm values already match; skipping upgrade'
else
  helm upgrade --install "$openbao_release" openbao/openbao \
    --kube-context "$kube_context" \
    --namespace "$namespace" \
    --version 0.30.9 \
    --values ci/openbao-values.yaml \
    --set-string server.image.repository=integration-aggregator-openbao-ci \
    --set-string server.image.tag=2.7.4 \
    --wait \
    --timeout 180s
fi
pod_name="${openbao_release}-0"
statefulset="$(kubectl --context "$kube_context" get statefulset "$openbao_release" --namespace "$namespace" -o jsonpath='{.status.updateRevision}')"
pod_revision="$(kubectl --context "$kube_context" get pod "$pod_name" --namespace "$namespace" -o jsonpath='{.metadata.labels.controller-revision-hash}' 2>/dev/null || true)"
if [[ -n "$statefulset" && "$pod_revision" != "$statefulset" ]]; then
  kubectl --context "$kube_context" delete pod "$pod_name" --namespace "$namespace" --wait=true
  for attempt in $(seq 1 30); do
    if kubectl --context "$kube_context" get pod "$pod_name" --namespace "$namespace" >/dev/null 2>&1; then
      break
    fi
    sleep 1
  done
fi
kubectl --context "$kube_context" wait --namespace "$namespace" --for=condition=Ready "pod/${openbao_release}-0" --timeout=180s
pod_revision="$(kubectl --context "$kube_context" get pod "$pod_name" --namespace "$namespace" -o jsonpath='{.metadata.labels.controller-revision-hash}')"
if [[ -n "$statefulset" && "$pod_revision" != "$statefulset" ]]; then
  echo 'OpenBao pod did not start from the current StatefulSet revision' >&2
  exit 1
fi

bao() {
  kubectl --context "$kube_context" exec -i --namespace "$namespace" "${openbao_release}-0" -- \
    env BAO_ADDR=http://127.0.0.1:8200 BAO_TOKEN=root bao "$@"
}

if ! bao plugin list secret | grep -q 'oauthapp'; then
  echo 'oauthapp was not registered by OpenBao dev plugin mode' >&2
  exit 1
fi
mounts="$(bao secrets list -format=json)"
mount_type="$(printf '%s' "$mounts" | jq -r '."oauth2/".type // empty')"
if [[ -z "$mount_type" ]]; then
  bao secrets enable -path=oauth2 oauthapp
elif [[ "$mount_type" != oauthapp ]]; then
  echo "oauth2/ is already enabled with unexpected type: $mount_type" >&2
  exit 1
fi
if ! bao secrets list | grep -q '^oauth2/'; then
  echo 'oauth2/ secrets engine did not appear in OpenBao' >&2
  exit 1
fi

desired_policy="$(cat <<'POLICY'
path "oauth2/servers/*" {
  capabilities = ["create", "update"]
}
path "oauth2/auth-code-url" {
  capabilities = ["update"]
}
path "oauth2/creds/*" {
  capabilities = ["create", "update", "read"]
}
POLICY
 )"
current_policy="$(bao policy read integration-aggregator 2>/dev/null || true)"
if [[ "$current_policy" != "$desired_policy" ]]; then
  printf '%s\n' "$desired_policy" | bao policy write integration-aggregator -
fi
unset current_policy desired_policy

existing_token="$(kubectl --context "$kube_context" get secret "$app_token_secret" --namespace "$app_namespace" -o jsonpath='{.data.OPENBAO_TOKEN}' 2>/dev/null | openssl base64 -d -A || true)"
token_valid=false
if [[ -n "$existing_token" ]]; then
  token_probe="$(kubectl --context "$kube_context" exec --namespace "$namespace" "${openbao_release}-0" -- \
    env BAO_ADDR=http://127.0.0.1:8200 "BAO_TOKEN=$existing_token" \
    bao read -format=json oauth2/creds/__provision_healthcheck__ 2>&1 || true)"
  if [[ "$token_probe" == *'No value found at oauth2/creds/__provision_healthcheck__'* ]]; then
    token_valid=true
  fi
fi
unset token_probe
unset existing_token

if [[ "$token_valid" != true ]]; then
  service_token="$(bao token create -format=json -no-default-policy -policy=integration-aggregator -ttl=1h | jq -er '.auth.client_token')"
  if [[ "${GITHUB_ACTIONS:-}" == true ]]; then
    echo "::add-mask::${service_token}"
  fi
  printf '%s' "$service_token" >"$token_file"
  unset service_token
  kubectl --context "$kube_context" create secret generic "$app_token_secret" \
    --namespace "$app_namespace" \
    --from-file="OPENBAO_TOKEN=${token_file}" \
  --dry-run=client -o yaml | kubectl apply -f -
fi
