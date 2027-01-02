# Integration Aggregator

One internal service other services ask for a user's OAuth access token.
OpenBao + the oauthapp plugin hold every secret and do the OAuth; this
service orchestrates. Design: [DESIGN.md](DESIGN.md).

## Quick start (Linux, macOS, WSL2 or GitHub Codespaces)

Needs: docker, minikube, kubectl, helm, jq, curl (k6 for `make e2e`).

```bash
make up          # minikube + OpenBao + plugin + service (safe to re-run)
make forward     # API on http://localhost:8080 (leave running)
make e2e         # in another terminal: mock OIDC smoke test + perf test
make down
```

## API

| Method & path | Purpose |
|---|---|
| `POST /providers` | Register `{name, type, client_id, client_secret[, scopes, issuer_url, auth_url, token_url]}` |
| `GET /providers` | List registered providers (no secrets) |
| `POST /providers/{p}/users/{u}/connect` | Returns `{auth_url, state}` |
| `GET /callback?code&state` | Completes the exchange inside OpenBao |
| `GET /{p}/{u}` | `202` + `Location: /requests/{id}` |
| `GET /requests/{id}` | `202` while pending; `200` with `access_token` or `error` |

`type` is one of `github`, `google`, `gitlab`, `oidc` (needs `issuer_url`),
`custom` (needs `auth_url`, `token_url`).

## Real GitHub flow

Create a GitHub OAuth app with callback `http://localhost:8080/callback`,
put its ID/secret in `.env` (copy `.env.example`), then:

```bash
./scripts/github-demo.sh 2>&1 | tee docs/github-demo-transcript.txt
```

## Layout

```
app/          service (api, OpenBao client, stores, workers)
tests/        unit tests (fake OpenBao)
deploy/chart/ Helm chart for the service
deploy/openbao/ OpenBao image with plugin, values, policy
deploy/mock-oidc/ local OIDC provider for CI
scripts/      configure-openbao, smoke, e2e, github-demo
perf/         k6 script, runner, report generator
```
