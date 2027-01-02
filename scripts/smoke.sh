#!/usr/bin/env bash
# End-to-end smoke test: register -> connect -> consent (mock OIDC) ->
# callback -> async token retrieval. Prints token length, never the token.
set -euo pipefail

API=${API:-http://localhost:8080}
MOCK_PUBLIC=${MOCK_PUBLIC:-http://localhost:8090}
MOCK_INTERNAL=${MOCK_INTERNAL:-http://mock-oidc.mock-oidc.svc.cluster.local:8080}
PROVIDER=${PROVIDER:-mock}
USER_ID=${USER_ID:-smoke-user}

step() { printf '\n==> %s\n' "$*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

step "register provider '$PROVIDER' (mock OIDC, via POST /providers)"
secret=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
body=$(jq -n --arg n "$PROVIDER" --arg s "$secret" --arg base "$MOCK_INTERNAL/default" \
  '{name:$n, type:"custom", client_id:"smoke-client", client_secret:$s,
    auth_url:($base+"/authorize"), token_url:($base+"/token"), scopes:["openid"]}')
code=$(curl -sS -o /tmp/reg.json -w '%{http_code}' -X POST "$API/providers" \
  -H 'content-type: application/json' --data-binary @- <<<"$body")
unset secret body
[[ $code == 201 || $code == 200 ]] || fail "register returned $code"
grep -q smoke-client /tmp/reg.json && fail "response leaked client config"
jq -c . /tmp/reg.json

step "start connection for user '$USER_ID'"
conn=$(curl -sSf -X POST "$API/providers/$PROVIDER/users/$USER_ID/connect")
auth_url=$(jq -r .auth_url <<<"$conn")
state=$(jq -r .state <<<"$conn")
echo "auth_url: ${auth_url%%\?*}?..."

step "user consents at the provider (mock OIDC)"
public_auth_url="${auth_url/$MOCK_INTERNAL/$MOCK_PUBLIC}"
resp=$(curl -sS -o /tmp/mock-body.txt -w '%{http_code} %{redirect_url}' "$public_auth_url")
http_code=${resp%% *}; redirect=${resp#* }
if [[ $redirect != *"/callback?"* && $http_code == 200 ]]; then
  echo "mock showed a login page, submitting it as '$USER_ID'"
  resp=$(curl -sS -o /tmp/mock-body.txt -w '%{http_code} %{redirect_url}' -X POST \
    --data-urlencode "username=$USER_ID" --data-urlencode 'claims={}' "$public_auth_url")
  http_code=${resp%% *}; redirect=${resp#* }
fi
if [[ $redirect != *"/callback?"* ]]; then
  echo "mock returned HTTP $http_code" >&2
  head -c 300 /tmp/mock-body.txt >&2; echo >&2
  fail "provider did not redirect to callback"
fi
[[ $redirect == *"state=$state"* ]] || fail "state not echoed by provider"
echo "provider redirected to /callback with code and state"

step "callback completes the code exchange inside OpenBao"
cb=$(curl -sSf "$API/callback?${redirect#*\?}")
jq -c . <<<"$cb"
[[ $(jq -r .status <<<"$cb") == connected ]] || fail "callback did not connect"

step "replayed callback is rejected"
replay=$(curl -sS -o /dev/null -w '%{http_code}' "$API/callback?${redirect#*\?}")
[[ $replay == 400 ]] || fail "replay returned $replay"
echo "400 as expected"

step "request token (async)"
hdrs=$(curl -sS -D - -o /dev/null "$API/$PROVIDER/$USER_ID")
grep -q '^HTTP/[0-9.]* 202' <<<"$hdrs" || fail "expected 202"
location=$(grep -i '^location:' <<<"$hdrs" | tr -d '\r' | awk '{print $2}')
echo "202 Accepted, Location: $location"

step "poll request until done"
for _ in $(seq 1 50); do
  res=$(curl -sS "$API$location")
  status=$(jq -r .status <<<"$res")
  [[ $status == pending || $status == running ]] || break
  sleep 0.2
done
[[ $status == done ]] || fail "request ended as $status ($(jq -r .error <<<"$res"))"
len=$(jq -r '.access_token | length' <<<"$res")
(( len > 0 )) || fail "empty token"
echo "status=done, access_token received (${len} chars, value not printed)"

step "token for a user who never connected fails cleanly"
loc=$(curl -sS -D - -o /dev/null "$API/$PROVIDER/nobody" | grep -i '^location:' | tr -d '\r' | awk '{print $2}')
sleep 0.5
[[ $(curl -sS "$API$loc" | jq -r .error) == not_connected ]] || fail "expected not_connected"
echo "failed with not_connected as expected"

printf '\nSMOKE TEST PASSED\n'
