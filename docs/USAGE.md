# Project usage

This guide covers the local service, Minikube deployment, API, tests, and live
GitHub OAuth demo. Assignment requirements remain in the root `README.md`.

## Prerequisites

- Go version specified by `go.mod`
- Docker Desktop, running before Minikube
- Minikube and `kubectl`
- Helm
- k6 for the performance test (`brew install k6` on macOS)
- `curl` and `jq` for the examples below

Docker must be running before `make up`. The target starts Minikube when its
selected profile is not running, then installs OpenBao and the oauthapp plugin,
creates the least-privilege service policy and token, enables `oauth2/`, and
deploys the Go service with the custom Helm chart. The plugin platform is
selected from the Minikube node architecture, so the same provisioning path
supports Apple Silicon ARM64 and GitHub Actions AMD64.

## Environment configuration

| Variable | Default | Purpose |
|---|---|---|
| `HTTP_ADDR` | `:8080` | HTTP listener address |
| `OPENBAO_ADDR` | `http://127.0.0.1:8200` | OpenBao API address |
| `OPENBAO_TOKEN` | none | OpenBao service token; required for OpenBao operations |
| `OAUTH_REDIRECT_URL` | `http://localhost:8080/callback` | OAuth callback URL |

The token is generated and stored in a Kubernetes Secret by `make up`; you do
not need to export it. Optional deployment selectors are:

```sh
MINIKUBE_PROFILE=integration-aggregator
KUBE_CONTEXT=integration-aggregator
OPENBAO_NAMESPACE=openbao
APP_NAMESPACE=integration-aggregator
```

Pass an override when invoking Make, for example
`make up MINIKUBE_PROFILE=integration-aggregator-test`. The exact profile name
`integration-aggregator` and names beginning with `integration-aggregator-`
are reserved for this assignment because `make down` can delete the selected
profile. `make down` refuses profile names outside that reserved family.

## Running with Makefile

```sh
make build             # Build the service image
make up                # Start Minikube if needed; provision OpenBao/plugin and deploy the app
make up                # Safe to repeat; reuses a valid service token
make test              # Run Go unit tests
make integration-test  # Run the live mock-OIDC/OpenBao integration test
make perf-test         # Load-test the token retrieval flow
make down              # Remove the app and OpenBao releases and app token Secret
```

`make up` provisions OpenBao through `ci/provision-openbao.sh`, builds and loads
the app image, creates or updates the service-token Secret, and installs or
upgrades both Helm releases. Repeated runs verify the existing plugin and
engine, update the policy, reuse a still-valid service token, and converge the
deployments. If the token has expired or OpenBao has restarted in dev mode, a
new least-privilege token is generated and the app deployment is refreshed.

`make down` deletes the dedicated Minikube profile selected by
`MINIKUBE_PROFILE`. This removes its application and OpenBao releases, all
assignment namespaces and resources, and the cluster itself. It does not touch
other Minikube profiles. Use the same profile value used for `make up`.

## Docker and Minikube deployment

Start Docker Desktop and run the complete deployment:

```sh
make up
kubectl --context integration-aggregator get pods -n openbao
kubectl --context integration-aggregator get pods -n integration-aggregator
kubectl --context integration-aggregator port-forward -n integration-aggregator \
  service/integration-aggregator 8080:8080
```

`make up` starts Minikube if needed, installs OpenBao with the architecture-
appropriate oauthapp binary from the pinned OCI image, verifies registration,
enables `oauth2/`, provisions the service token, then builds and loads the
multi-stage app image before Helm deploys it. To build the app image without
deploying it:

```sh
docker build -t integration-aggregator:local .
```

In another terminal, check the health endpoint:

```sh
curl -fsS http://127.0.0.1:8080/health
```

## API usage

Register a provider. Client credentials are sent to the API and stored by
OpenBao; the response does not return the client secret:

```sh
export GITHUB_CLIENT_ID="<GitHub OAuth client ID>"
export GITHUB_CLIENT_SECRET="<GitHub OAuth client secret>"
jq -n --arg id "$GITHUB_CLIENT_ID" --arg secret "$GITHUB_CLIENT_SECRET" \
  '{name:"github", provider:"github", client_id:$id, client_secret:$secret}' |
  curl -fsS -X POST http://127.0.0.1:8080/providers \
    -H 'Content-Type: application/json' --data-binary @-
```

Start the user consent flow. The response contains an authorization URL and
state; open the URL in a browser:

```sh
connect="$(curl -fsS -X POST \
  http://127.0.0.1:8080/providers/github/users/demo-user/connect)"
open "$(printf '%s' "$connect" | jq -r .auth_url)"
```

After consent, GitHub redirects to `/callback`; the service passes the code
to OpenBao for exchange. Request a token asynchronously and poll the request
ID from the `202` response:

```sh
request="$(curl -fsS http://127.0.0.1:8080/github/demo-user)"
request_id="$(printf '%s' "$request" | jq -r .request_id)"
while :; do
  result="$(curl -fsS "http://127.0.0.1:8080/requests/$request_id")"
  status="$(printf '%s' "$result" | jq -r .status)"
  if [ "$status" = completed ]; then
    printf '%s' "$result" | jq '{status, result:{access_token:"[REDACTED]"}}'
    break
  fi
  if [ "$status" = failed ]; then
    printf '%s\n' 'Token retrieval failed' >&2
    break
  fi
  sleep 0.2
done
```

The endpoints are `GET /health`, `POST /providers`,
`POST /providers/{provider}/users/{user}/connect`, `GET /callback`,
`GET /{provider}/{user}`, and `GET /requests/{id}`. The token appears only in
the completed token request response. Do not paste token values into logs,
screenshots, or recordings.

## Unit and integration testing

```sh
make test
helm lint deploy/helm/integration-aggregator
make integration-test
```

The integration test calls `make up` first, so it also works on a clean local
machine. It deploys a temporary `mock-oauth2-server`, registers a generated
OIDC provider through `POST /providers`, performs the authorization redirect
and callback, and polls for a token returned by the real OpenBao plugin. The
test client ID and secret are generated in memory. The mock resources and
port-forwards are removed when the test exits.

GitHub Actions installs Minikube, then runs the same `make up` path before the
integration test. It calls `make up` repeatedly to check safe reapplication,
uploads the integration log and performance report as artifacts, and publishes
the app image and Helm chart to GHCR on successful pushes to `main`.

## Performance testing

Run `make integration-test` first so the `integration-test/test-user`
credential exists in OpenBao. Then run:

```sh
make perf-test
```

The k6 test sends asynchronous token requests and polls them to completion for
20 seconds at 1, 5, and 10 virtual users. It writes p50/p95 end-to-end latency,
successful flows per second, and success rate to `perf/REPORT.md`. Latency is
recorded only for completed responses containing an access token; tokens are
never included in the report.

## GitHub OAuth demo

Create a GitHub OAuth App and set its callback URL to
`http://localhost:8080/callback`. Keep its client ID and secret in shell
environment variables as shown above. Start the app port-forward, register
the provider, then run the connect command and complete consent in the
browser. The callback completes the exchange through OpenBao. The API example
above requests the token and polls until completion.

For a committed terminal transcript or recording, redact the access token,
client secret, and OpenBao service token. The automated local OIDC test proves
the CI flow but does not replace the real GitHub consent demonstration.
