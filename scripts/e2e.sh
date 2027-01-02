#!/usr/bin/env bash
# Port-forward the API and mock OIDC, then run the smoke and perf tests.
set -euo pipefail
CTX=${KUBE_CONTEXT:-minikube}

kubectl --context "$CTX" -n aggregator port-forward svc/aggregator 8080:80 >/tmp/pf-api.log 2>&1 &
PF_API=$!
kubectl --context "$CTX" -n mock-oidc port-forward svc/mock-oidc 8090:8080 >/tmp/pf-mock.log 2>&1 &
PF_MOCK=$!
trap 'kill $PF_API $PF_MOCK 2>/dev/null || true' EXIT

for _ in $(seq 1 30); do
  curl -sf http://localhost:8080/readyz >/dev/null && curl -sf \
    http://localhost:8090/default/.well-known/openid-configuration >/dev/null && break
  sleep 1
done

./scripts/smoke.sh
if [[ ${SKIP_PERF:-0} != 1 ]]; then
  ./perf/run.sh
fi
