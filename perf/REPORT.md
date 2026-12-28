# Performance report

Generated: 2026-12-27 11:25 UTC

Load duration per concurrency level: `20s`.

| Concurrent virtual users | p50 end-to-end latency | p95 end-to-end latency | Throughput | Successful flows |
|---:|---:|---:|---:|---:|
| 1 | 104.0 ms | 104.0 ms | 9.65 flows/s | 100.0% |
| 5 | 104.0 ms | 106.0 ms | 48.06 flows/s | 100.0% |
| 10 | 162.0 ms | 207.1 ms | 66.57 flows/s | 100.0% |

Measurements include the full asynchronous request and polling flow against the running API and OpenBao plugin. Throughput counts successfully completed token flows per second.

The script requests a token asynchronously, polls its request ID, and records latency only after a completed response contains an access token. OAuth tokens are never written to this report.
