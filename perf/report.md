# Performance report: token retrieval

Generated 2027-01-02 10:01 UTC on runnervmtxfie.

| VUs | completed tokens/s | HTTP req/s | enqueue p50 / p95 (ms) | time-to-token p50 / p95 (ms) | failed |
|---:|---:|---:|---:|---:|---:|
| 5 | 93.1 | 270.2 | 2.2 / 5.5 | 57.0 / 63.0 | 0 |
| 20 | 123.3 | 352.1 | 39.9 / 70.5 | 179.0 / 225.5 | 0 |
| 50 | 85.6 | 475.4 | 84.3 / 100.5 | 577.0 / 722.9 | 0 |

**Method.** k6 calls `GET /{provider}/{user}` (expects 202), then polls
`/requests/{id}` every 50 ms until `done`. *Time-to-token* is what a caller
actually waits; *enqueue* is the 202 response alone. Every request reads the
token from OpenBao (the plugin decides whether to refresh).

**Caveats, stated honestly.**
- Run on a shared GitHub-hosted runner, against single-node minikube, through
  `kubectl port-forward`. Port-forward is itself a bottleneck, so absolute
  numbers are a floor, not a capacity figure.
- One replica, fixed worker count, OpenBao in dev mode (in-memory storage).
- Polling interval (50 ms) adds up to 50 ms to time-to-token and inflates
  HTTP req/s with poll traffic.

