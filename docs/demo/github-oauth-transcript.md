# Real GitHub OAuth demo transcript

Date: 2026-12-27  
Environment: macOS ARM64, Minikube profile `integration-aggregator`, local service at `http://localhost:8080`.

This is a redacted terminal transcript of the real GitHub OAuth consent flow. The
client ID and secret were loaded from the ignored `.env.local` file. No
credential, authorization URL, state, authorization code, request ID, or token
value is included below.

````text
$ make up
OpenBao plugin registered and oauth2/ enabled.
Application Helm deployment rolled out successfully.

$ set -a; source .env.local; set +a
$ http_code="$(python3 -c 'import json,os; print(json.dumps({"name":"github","provider":"github","client_id":os.environ["GITHUB_CLIENT_ID"],"client_secret":os.environ["GITHUB_CLIENT_SECRET"]}))' | curl -sS -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:8080/providers -H 'Content-Type: application/json' --data-binary @-)"
$ unset GITHUB_CLIENT_ID GITHUB_CLIENT_SECRET
GitHub provider registration: HTTP 201

$ auth_url="$(curl -fsS -X POST http://127.0.0.1:8080/providers/github/users/demo-user/connect | python3 -c 'import json,sys; print(json.load(sys.stdin)["auth_url"])')"
$ open "$auth_url"; unset auth_url
Authorization page opened; URL and state were not printed.

[Browser] GitHub consent completed and redirected to the local /callback endpoint.

```sh
python3 - <<'PY'
import json
import time
import urllib.error
import urllib.request

base = 'http://127.0.0.1:8080'
with urllib.request.urlopen(f'{base}/github/demo-user', timeout=10) as response:
    accepted_code = response.status
    location = response.headers.get('Location', '')
    queued = json.load(response)
request_id = queued.get('request_id', '')
if accepted_code != 202 or queued.get('status') != 'pending' or not request_id or location != f'/requests/{request_id}':
    raise SystemExit('unexpected async acceptance response')
print('GET /github/demo-user -> HTTP 202; status=pending; request ID and Location verified (redacted).')
for _ in range(120):
    try:
        with urllib.request.urlopen(f'{base}{location}', timeout=10) as response:
            result = json.load(response)
            code = response.status
    except urllib.error.HTTPError as error:
        raise SystemExit(f'polling returned HTTP {error.code}')
    state = result.get('status')
    if state == 'pending':
        time.sleep(0.25)
        continue
    if state == 'completed' and code == 200 and result.get('result', {}).get('access_token'):
        print('GET /requests/[REDACTED] -> HTTP 200; status=completed; access token present (redacted).')
        raise SystemExit(0)
    raise SystemExit(f'polling ended with HTTP {code}; status={state or "missing"}')
raise SystemExit('polling timed out; no token value was printed')
PY
```
HTTP 202; status=pending; request ID and Location verified (redacted).
HTTP 200; status=completed; access token present (redacted).
````

The browser consent and callback were performed against GitHub. Token retrieval
completed through the application and OpenBao oauthapp plugin. This transcript
contains no reusable OAuth credentials or token data.
