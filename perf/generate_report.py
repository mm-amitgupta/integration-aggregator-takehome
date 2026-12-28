#!/usr/bin/env python3
"""Turn k6 summary-export JSON files into a compact Markdown report."""

from __future__ import annotations

import argparse
import json
from datetime import datetime, timezone
from pathlib import Path


def metric_values(summary: dict, name: str) -> dict:
    return summary.get("metrics", {}).get(name, {}).get("values", {})


def format_ms(value: object) -> str:
    if not isinstance(value, (int, float)):
        return "not measured"
    return f"{value:.1f} ms"


def required_metric_values(summary: dict, name: str, path: Path) -> dict:
    values = metric_values(summary, name)
    if not values:
        raise ValueError(f"{path}: required k6 metric {name!r} is missing or has no values")
    return values


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--results-dir", type=Path, required=True)
    parser.add_argument("--levels", default="1 5 10")
    parser.add_argument("--duration", default="20s")
    parser.add_argument("--output", type=Path, default=Path("perf/REPORT.md"))
    args = parser.parse_args()

    levels = args.levels.split()
    rows: list[str] = []
    found = 0
    for level in levels:
        summary_path = args.results_dir / f"summary-{level}.json"
        if not summary_path.exists():
            rows.append(f"| {level} | not measured | not measured | not measured | not measured |")
            continue

        with summary_path.open(encoding="utf-8") as summary_file:
            summary = json.load(summary_file)
        found += 1
        latency = required_metric_values(summary, "token_flow_duration", summary_path)
        success = required_metric_values(summary, "token_flow_success", summary_path)
        if "rate" in success:
            success_rate = success["rate"]
        else:
            attempts = success.get("passes", 0) + success.get("fails", 0)
            if attempts == 0:
                raise ValueError(f"{summary_path}: token_flow_success has no attempts")
            success_rate = success["passes"] / attempts

        if "passes" in success and summary.get("state", {}).get("testRunDurationMs", 0) > 0:
            throughput = success["passes"] / (summary["state"]["testRunDurationMs"] / 1000)
        else:
            iterations = required_metric_values(summary, "iterations", summary_path)
            throughput = iterations["rate"] * success_rate
        rows.append(
            "| {level} | {p50} | {p95} | {throughput:.2f} flows/s | {success:.1%} |".format(
                level=level,
                p50=format_ms(latency.get("p(50)", latency.get("med"))),
                p95=format_ms(latency.get("p(95)")),
                throughput=throughput,
                success=success_rate,
            )
        )

    generated = datetime.now(timezone.utc).strftime("%Y-%m-%d %H:%M UTC")
    note = (
        "Measurements include the full asynchronous request and polling flow against the running API "
        "and OpenBao plugin. Throughput counts successfully completed token flows per second."
    )
    if found == 0:
        note = (
            "No k6 summaries were available in this run, so no latency or throughput values are claimed. "
            "Run `make integration-test` followed by `make perf-test` against a working Minikube cluster."
        )

    report = "\n".join(
        [
            "# Performance report",
            "",
            f"Generated: {generated}",
            "",
            f"Load duration per concurrency level: `{args.duration}`.",
            "",
            "| Concurrent virtual users | p50 end-to-end latency | p95 end-to-end latency | Throughput | Successful flows |",
            "|---:|---:|---:|---:|---:|",
            *rows,
            "",
            note,
            "",
            "The script requests a token asynchronously, polls its request ID, and records latency only after a completed response contains an access token. OAuth tokens are never written to this report.",
            "",
        ]
    )
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(report, encoding="utf-8")
    print(f"Wrote performance report to {args.output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
