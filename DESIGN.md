# Design

## Architecture and data placement

The Gin HTTP server is a small orchestration layer around OpenBao's `oauth2/`
secrets engine. Provider registration, OAuth handling, and asynchronous request
handling have separate packages. The OpenBao client is the only package that
calls the OpenBao API. The application is deployed as one replica behind a
Kubernetes ClusterIP Service and reaches OpenBao by Kubernetes service DNS.

An operator registers a provider through `POST /providers`; the service sends
its configuration, including the client secret, to OpenBao. A connect request
creates a random OAuth state and holds its provider/user mapping in memory.
The oauthapp plugin constructs the authorization URL. The callback consumes
the state and sends the code to the plugin, which exchanges it and stores the
tokens. A token request returns `202` and a request ID immediately; a goroutine
reads the credential from OpenBao and the caller polls for the result. OpenBao
owns token refresh.

OpenBao holds OAuth client secrets and all tokens because they are sensitive
credentials and must not be stored in service files or logs. The service keeps
only transient state and async request status/results in memory. Its token is
scoped to the provider configuration, authorization URL, and credential paths
the service uses. The local OIDC provider drives the automated integration
test. Mock OIDC is the second provider alongside GitHub, and it exercises the
same API as a real provider.

## Scaling and production changes

More than one service replica breaks the in-memory handoffs: a callback can
reach a different replica from the connect request, and a poll can reach a
replica that does not know the request ID. Restarts also lose state and
pending results. Session affinity would only reduce these failures. A
multi-replica design should store OAuth state in a shared store with atomic,
single-use consumption and use a shared queue plus result store for async
work. OpenBao remains the store for OAuth credentials and tokens.

OpenBao dev mode is for this take-home. Its backend is in memory, its root
token is intended for development, and it skips production initialization,
unsealing, and TLS. A production deployment should use persistent HA storage,
TLS, Kubernetes authentication, short-lived least-privilege service tokens,
managed unseal keys or an HSM/KMS, and a pinned plugin release with a controlled
upgrade process. The API also needs caller authentication and authorization,
rate limits, edge request limits, redacted structured logs, metrics, and an
operational process for rotating OAuth client credentials.
