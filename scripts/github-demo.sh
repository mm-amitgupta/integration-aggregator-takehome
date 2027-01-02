#!/usr/bin/env bash
# Real-provider proof (GitHub). Needs `make up` and a port-forward on :8080.
# Record it:  ./scripts/github-demo.sh 2>&1 | tee docs/github-demo-transcript.txt
set -euo pipefail
[[ -f .env ]] && set -a && . ./.env && set +a
: "${GITHUB_CLIENT_ID:?set it in .env}" "${GITHUB_CLIENT_SECRET:?set it in .env}"
API=${API:-http://localhost:8080}
USER_ID=${1:-demo-user}

echo "==> POST /providers (github)  [secret sent to OpenBao only]"
jq -n --arg id "$GITHUB_CLIENT_ID" --arg s "$GITHUB_CLIENT_SECRET" \
  '{name:"github", type:"github", client_id:$id, client_secret:$s, scopes:["read:user"]}' |
  curl -sS -X POST "$API/providers" -H 'content-type: application/json' --data-binary @- | jq -c .

echo "==> POST /providers/github/users/$USER_ID/connect"
conn=$(curl -sSf -X POST "$API/providers/github/users/$USER_ID/connect")
echo
echo "Open this URL in your browser and approve:"
jq -r .auth_url <<<"$conn"
echo
read -r -p "Paste the full URL the browser was redirected to: " cb
echo
echo "==> GET /callback"
curl -sS "$API/callback?${cb#*\?}" | jq -c .

echo "==> GET /github/$USER_ID"
loc=$(curl -sS -D - -o /dev/null "$API/github/$USER_ID" | grep -i '^location:' | tr -d '\r' | awk '{print $2}')
echo "202 Accepted, Location: $loc"
sleep 1
res=$(curl -sS "$API$loc")
tok=$(jq -r '.access_token // empty' <<<"$res")
echo "==> GET $loc -> status=$(jq -r .status <<<"$res")"
if [[ -n $tok ]]; then
  echo "access_token: ${tok:0:4}**** (${#tok} chars, masked)"
  code=$(curl -sS -o /tmp/gh.json -w '%{http_code}' -H "Authorization: Bearer $tok" https://api.github.com/user)
  echo "==> GitHub /user with that token: HTTP $code, login=$(jq -r .login /tmp/gh.json)"
fi
unset tok
