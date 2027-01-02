
# DESIGN

## Architecture

```
caller ──► Integration Aggregator (FastAPI, 1 pod) ──► OpenBao (dev) + oauthapp plugin ──► GitHub / Google / OIDC
              │  in-memory: providers, OAuth states,          holds: client secrets, all tokens;
              │  async requests, worker queue                 does: code exchange + refresh
```

The service orchestrates only. It implements no OAuth and stores no tokens:
`POST /providers` writes `oauth2/servers/<name>`; `connect` reads an
authorization URL from `oauth2/auth-code-url`; `/callback` writes the code to
`oauth2/creds/<provider>_<user>` (the plugin exchanges it); token reads go to
`oauth2/creds/<provider>_<user>` (the plugin refreshes if needed).

## What lives where, and why

| Data | Where | Why |
|---|---|---|
| Client secrets, access/refresh tokens | OpenBao only | Single audited secret store; plugin owns refresh |
| Provider name/type/scopes | Service memory | Non-secret, needed to route requests |
| OAuth `state` → (provider, user) | Service memory, 10 min TTL, single use | CSRF protection; short-lived |
| Async request status (+ token until polled) | Service memory, 60 s TTL after completion | Required by the 202 flow; expires fast |
| Service's OpenBao token | K8s Secret mounted as a file | Never in env, repo, or logs |

Leak controls: no uvicorn access log (query strings carry codes); our own log
line has path only; validation errors are rewritten so inputs are never echoed;
`client_secret` is a `SecretStr`; token responses are `Cache-Control: no-store`;
scripts print token length, never the value.

## Async model

`GET /{p}/{u}` creates a request, puts its id on a bounded `asyncio.Queue`
and returns `202` + `Location`. N worker tasks read from OpenBao. A request
moves `pending → running` only through `claim()`, so it is fulfilled at most
once even if queued twice. Full queue → `503 Retry-After`, never a silent drop.

**More than one replica breaks:** a callback's `state`, a poll's request id,
and the provider registry exist only in the pod that created them; with a
load balancer in front, callbacks and polls land on the wrong pod (400/404).
A `Recreate` rollout strategy is used for the same reason.
**Fix:** move states and request status to Redis (TTL keys), the queue to
Redis Streams or NATS, and provider metadata to OpenBao KV or a small DB.
Sticky sessions would only hide the problem.

## OpenBao in dev mode

Fine here, but it skips: **persistence** (in-memory; a restart loses plugin
mount, providers and tokens, so `make up` re-checks and re-creates the
service token), **unsealing** (auto-unsealed, single key), and **TLS**
(plain HTTP). The root token is random per machine, kept in `.secrets/`
(gitignored). The service uses a periodic token with a least-privilege
policy (`deploy/openbao/aggregator-policy.hcl`) and renews it hourly.

## Providers

GitHub is the real provider (see `docs/github-demo-transcript.txt`). The
second provider in CI is navikt/mock-oauth2-server, registered through the
same `POST /providers` path (as `type: custom`). Google is supported
(`type: google`).  Google was not tested; the mock OIDC provider serves as the second provider, as the brief allows.

## What I would change for production

1. **Authenticate callers** (mTLS or service JWTs) and authorize per
   provider/user. Today anyone who can reach the API can fetch any token.
2. OpenBao HA (Raft), auto-unseal via KMS, TLS everywhere, audit device on.
3. Kubernetes auth method instead of a periodic token.
4. Shared state (above) and `replicaCount > 1` with a PodDisruptionBudget.
5. Metrics (queue depth, OpenBao latency), tracing, NetworkPolicies.
