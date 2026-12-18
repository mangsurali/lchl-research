#!/bin/sh
set -eu

# Sequential batch experiment runner with inter-scenario cooldown
ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
EXP_ROOT=$(CDPATH= cd -- "$ROOT_DIR/.." && pwd)

PAUSE_BETWEEN=${PAUSE_BETWEEN:-60}
SURGE_RUNS=${SURGE_RUNS:-3}
BASELINE_RUNS=${BASELINE_RUNS:-1}
RESULTS_ROOT=${RESULTS_ROOT:-$EXP_ROOT/results/custom-runs}
export RESULTS_ROOT

run_scenario() {
  scenario=$1
  runs=$2

  echo "================================================================="
  echo " Starting Scenario: $scenario ($runs run(s))"
  echo "================================================================="

  i=1
  while [ "$i" -le "$runs" ]; do
    echo "\n>>> Running $scenario [Replicate $i of $runs] <<<"
    REPLICATE=$i "$ROOT_DIR/pilot-closed-loop/run-experiment.sh" "$scenario"

    if [ "$i" -lt "$runs" ]; then
      echo "Inter-replicate cooldown: 15s..."
      sleep 15
    fi
    i=$((i + 1))
  done
}

echo "================================================================="
echo " Starting Batch Multi-Phase Experiment Suite"
echo " Baseline Runs : $BASELINE_RUNS"
echo " Surge Runs    : $SURGE_RUNS"
echo " Cooldown Gap  : ${PAUSE_BETWEEN}s"
echo " Output Root   : $RESULTS_ROOT"
echo "================================================================="

# 1. Constant Baseline Benchmark
if [ "$BASELINE_RUNS" -gt 0 ]; then
  run_scenario constant-baseline "$BASELINE_RUNS"
  echo "\nCooling down for ${PAUSE_BETWEEN}s before surge scenario..."
  sleep "$PAUSE_BETWEEN"
fi

# 2. Multi-Phase Surge Scenario (Warmup -> Step Spike -> Oscillation -> Super Spike -> Cooldown)
if [ "$SURGE_RUNS" -gt 0 ]; then
  run_scenario multi-phase-surge "$SURGE_RUNS"
fi

echo "\n================================================================="
echo " All Batch Experiments Completed Successfully!"
echo " Check results under: $RESULTS_ROOT"
echo "================================================================="
