#!/bin/sh
set -eu

# =================================================================
# Order Creation Spectrum Benchmark Runner
# Workloads (Tahap 1 Baseline & Tahap 2 Close-Loop+Orchestrator):
#   1. Sync Lock Contention (POST /api/v1/orders/sync)
#   2. Standard ACID Order  (POST /api/v1/orders)
#   3. Async Queue Pipeline (POST /api/v1/orders/async)
#
# Load Pattern (Multi-Phase Surge pada scenarios/order-*.env):
#   - Warmup Baseline       (5s  @ 25 RPS)
#   - Instant Step Spike    (20s @ 100 RPS)
#   - Step-Down Oscillation (48s @ Base 300 ± 100 RPS, period 4s)
#   - Secondary Super-Spike (40s @ 1000 RPS)
#   - Cooldown Recovery     (5s  @ 25 RPS)
# =================================================================

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
EXP_ROOT=$(CDPATH= cd -- "$ROOT_DIR/.." && pwd)
ENV_FILE="$ROOT_DIR/config/environment.env"

CALLER_HOST_IP="${HOST_IP:-}"
[ -f "$ENV_FILE" ] && . "$ENV_FILE"
HOST_IP="${CALLER_HOST_IP:-${HOST_IP:-127.0.0.1}}"

COOLDOWN_GAP=${COOLDOWN_GAP:-120}
REPEATS=${REPEATS:-10}
RESULTS_ROOT=${RESULTS_ROOT:-$EXP_ROOT/results/custom-runs/order-spectrum-$(date -u +%Y%m%dT%H%M%SZ)}

WORKLOADS="order-sync-lock order-standard-acid order-async-queue"
if [ $# -gt 0 ]; then
  WORKLOADS="$*"
fi

RESULTS_RECORD="/tmp/order-spectrum-runs-$$.txt"
rm -f "$RESULTS_RECORD"

echo "================================================================="
echo " Starting Order Spectrum Multi-Phase Benchmark Suite"
echo " Target Host IP : $HOST_IP"
echo " Workloads      : $WORKLOADS"
echo " Repeats        : $REPEATS"
echo " Cooldown Gap   : ${COOLDOWN_GAP}s"
echo " Output Root    : $RESULTS_ROOT"
echo " Flow           : Warmup -> Step Spike -> Oscillation -> Super-Spike -> Cooldown"
echo "================================================================="

for scenario in $WORKLOADS; do
  rep=1
  while [ "$rep" -le "$REPEATS" ]; do
    echo "\n================================================================="
    echo " [TEST] Executing Workload: $scenario (Run $rep/$REPEATS)"
    echo "================================================================="

    OUTPUT_DIR=$(HOST_IP="$HOST_IP" RESULTS_ROOT="$RESULTS_ROOT" REPLICATE="$rep" \
      "$ROOT_DIR/pilot-closed-loop/run-experiment.sh" "$scenario" | tee /dev/tty | grep "Results directory" | awk '{print $NF}' | tr -d '\r')

    if [ -n "$OUTPUT_DIR" ] && [ -f "$OUTPUT_DIR/summary.json" ]; then
      echo "$scenario|$rep|$OUTPUT_DIR" >> "$RESULTS_RECORD"
    fi

    echo "Inter-run cooldown for ${COOLDOWN_GAP}s..."
    sleep "$COOLDOWN_GAP"
    rep=$((rep + 1))
  done
done

echo "\n================================================================="
echo " ORDER SPECTRUM COMPARISON SUMMARY"
echo "================================================================="
printf "%-26s | %-8s | %-10s | %-10s | %-10s | %-10s | %-10s\n" \
  "Workload" "Sent" "Success(%)" "Conf(409)" "Mean (ms)" "p95 (ms)" "p99 (ms)"
echo "----------------------------------------------------------------------------------------------------"

if [ -f "$RESULTS_RECORD" ]; then
  while IFS="|" read -r sc rep dir; do
    if [ -f "$dir/summary.json" ]; then
      python3 - "$sc" "$rep" "$dir/summary.json" <<'PY'
import sys, json

sc = sys.argv[1]
rep = sys.argv[2]
summary_file = sys.argv[3]

with open(summary_file) as f:
    d = json.load(f)

label = f"{sc} (r{rep})"
sent = d.get('total_sent', 0)
succ = d.get('total_success', 0)
conf = d.get('total_conflicts', 0)
succ_pct = f"{(succ / max(1, sent)) * 100:.1f}%"
mean_lat = f"{d.get('mean_latency_ms', 0):.2f}"
p95_lat = f"{d.get('p95_latency_ms', 0):.2f}"
p99_lat = f"{d.get('p99_latency_ms', 0):.2f}"

print(f"{label:<26} | {sent:<8} | {succ_pct:<10} | {conf:<10} | {mean_lat:<10} | {p95_lat:<10} | {p99_lat:<10}")
PY
    fi
  done < "$RESULTS_RECORD"
  rm -f "$RESULTS_RECORD"
fi
echo "================================================================="
