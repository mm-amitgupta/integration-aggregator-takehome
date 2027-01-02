"""Turn k6 summary JSON files into a short markdown report."""
import json
import platform
import sys
from datetime import datetime, timezone
from pathlib import Path


def values(metrics, name):
    return metrics.get(name, {}).get("values", {})


def main(results_dir: str) -> None:
    files = sorted(Path(results_dir).glob("summary-*.json"),
                   key=lambda p: int(p.stem.split("-")[1]))
    print("# Performance report: token retrieval\n")
    print(f"Generated {datetime.now(timezone.utc):%Y-%m-%d %H:%M UTC} on "
          f"{platform.node() or 'unknown host'}.\n")
    print("| VUs | completed tokens/s | HTTP req/s | enqueue p50 / p95 (ms) "
          "| time-to-token p50 / p95 (ms) | failed |")
    print("|---:|---:|---:|---:|---:|---:|")
    for f in files:
        data = json.loads(f.read_text())
        m = data["metrics"]
        duration_s = max(data.get("state", {}).get("testRunDurationMs", 0) / 1000, 1e-9)
        vus = f.stem.split("-")[1]
        enq = values(m, "http_req_duration{name:enqueue}")
        e2e = values(m, "token_e2e")
        completed = (values(m, "iterations").get("count", 0)
                     - values(m, "token_failed").get("count", 0))
        print(f"| {vus} | {completed / duration_s:.1f} | {values(m, 'http_reqs').get('rate', 0):.1f} "
              f"| {enq.get('med', 0):.1f} / {enq.get('p(95)', 0):.1f} "
              f"| {e2e.get('med', 0):.1f} / {e2e.get('p(95)', 0):.1f} "
              f"| {int(values(m, 'token_failed').get('count', 0))} |")
    print("""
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
""")


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "results")
