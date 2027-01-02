#!/usr/bin/env bash
# Runs perf/token.js at several concurrency levels and writes perf/report.md.
set -euo pipefail
cd "$(dirname "$0")"
LEVELS=${LEVELS:-"5 20 50"}
DURATION=${DURATION:-30s}
mkdir -p results
rc=0
for vus in $LEVELS; do
  echo "==> k6: ${vus} VUs for ${DURATION}"
  k6 run --quiet --vus "$vus" --duration "$DURATION" -e VUS="$vus" \
    -e SUMMARY_OUT="results/summary-${vus}.json" token.js || rc=$?
done
python3 report.py results > report.md
cp report.md results/report.md
cat report.md
exit "$rc"
