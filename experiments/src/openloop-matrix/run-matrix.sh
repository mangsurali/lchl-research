#!/usr/bin/env bash
# Open-Loop Experiment Matrix: scenarios x configurations x replicates.
# Within each replicate the configuration order is shuffled (seeded), so slow
# drift of the host (thermal, page cache, disk) is spread over all configs.
#
#   HOST_IP=<CLUSTER_HOST_IP> REPS=5 \
#   SCENARIOS="openloop-order-standard-acid openloop-order-async-queue" \
#   CONFIGS="B0-static B1-hpa-cpu P0-orch-legacy P1-orch-tiered A1-no-tier2 A2-no-tier3 A3-no-tier4 A4-tier4-only" \
#   ./openloop-matrix/run-matrix.sh
#
# Resume: runs whose directory already contains summary.json are skipped.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
SRC_ROOT=$(cd "$HERE/.." && pwd)
EXP_ROOT=$(cd "$SRC_ROOT/.." && pwd)
. "$HERE/lib.sh"

REPS=${REPS:-5}
SCENARIOS=${SCENARIOS:-"openloop-order-standard-acid openloop-order-async-queue"}
CONFIGS=${CONFIGS:-"B0-static B1-hpa-cpu P0-orch-legacy P1-orch-tiered A1-no-tier2 A2-no-tier3 A3-no-tier4 A4-tier4-only"}
MATRIX_ID=${MATRIX_ID:-matrix-$(date -u +%Y%m%d)}
# New matrix runs write under results/openloop-matrix-runs/<MATRIX_ID> so the
# archived reference dataset in results/02-main-openloop-matrix/ is never overwritten.
OUT_ROOT=${OUT_ROOT:-$EXP_ROOT/results/openloop-matrix-runs/$MATRIX_ID}
export SLO_MS=${SLO_MS:-1000} ARRIVAL=${ARRIVAL:-uniform} LOADGEN_SEED=${LOADGEN_SEED:-42}
mkdir -p "$OUT_ROOT"

# ---- preflight -------------------------------------------------------------
python3 -c "import aiohttp" || { echo "Install loadgen deps first: pip install -r $SRC_ROOT/requirements-loadgen.txt"; exit 1; }
k get deployment holistic-orchestrator >/dev/null || { echo "holistic-orchestrator not deployed in namespace $NS"; exit 1; }
if echo "$CONFIGS" | grep -q hpa; then
  $KUBECTL top nodes >/dev/null 2>&1 || { echo "metrics-server missing (needed by B1-hpa-cpu)"; exit 1; }
fi
"$HERE/env-snapshot.sh" "$OUT_ROOT" >/dev/null || true
cp -r "$HERE/configs" "$OUT_ROOT/configs-used"

total=$(( REPS * $(echo $SCENARIOS | wc -w) * $(echo $CONFIGS | wc -w) ))
n=0
log "open-loop matrix $MATRIX_ID: $total runs -> $OUT_ROOT"

for rep in $(seq 1 "$REPS"); do
  for scen in $SCENARIOS; do
    order=$(python3 -c "import random,sys; c=sys.argv[2:]; random.Random(int(sys.argv[1])).shuffle(c); print(' '.join(c))" "$rep$(echo "$scen" | cksum | cut -d' ' -f1)" $CONFIGS)
    for cfg in $order; do
      n=$((n + 1))
      dest="$OUT_ROOT/$scen/$cfg"
      mkdir -p "$dest"
      if ls "$dest"/*-r"$rep"/summary.json >/dev/null 2>&1; then
        log "[$n/$total] skip $scen/$cfg r$rep (done)"; continue
      fi
      log "[$n/$total] $scen / $cfg / r$rep"
      "$HERE/reset-state.sh" "$HERE/configs/$cfg.env" 2>&1 | tee -a "$OUT_ROOT/matrix.log"
      . "$HERE/configs/$cfg.env"

      run_start=$(date -u +%Y-%m-%dT%H:%M:%SZ)
      REPLICATE=$rep CONFIG_ID=$cfg SCENARIO_NAME=$scen RESULTS_ROOT="$dest" EXPERIMENT_TAG="$cfg" \
        "$SRC_ROOT/pilot-closed-loop/run-experiment.sh" "$scen" 2>&1 | tee -a "$OUT_ROOT/matrix.log" || true
      run_dir=$(ls -d "$dest"/*-r"$rep" 2>/dev/null | tail -1)
      [ -n "$run_dir" ] || { log "no run dir produced"; continue; }

      # ---- post-run artefacts ----
      k logs deployment/holistic-orchestrator --since-time="$run_start" > "$run_dir/orchestrator.log" 2>&1 || true
      grep -o 'DECISION {.*}' "$run_dir/orchestrator.log" | sed 's/^DECISION //' > "$run_dir/decisions.jsonl" || true
      psql_app < "$HERE/sql/snapshot-statements.sql" > "$run_dir/pg_stat_statements.csv" 2>&1 || true
      psql_app < "$HERE/sql/snapshot-db.sql" > "$run_dir/pg_stat_database.csv" 2>&1 || true
      printf 'SHOW STATS;\nSHOW POOLS;\nSHOW CONFIG;\n' | pgb_admin > "$run_dir/pgbouncer_show.txt" 2>&1 || true
      k get events --sort-by=.lastTimestamp > "$run_dir/k8s_events.txt" 2>&1 || true
      k get hpa -o wide > "$run_dir/hpa.txt" 2>&1 || true
      k get pods -o wide > "$run_dir/pods_after.txt" 2>&1 || true
      sleep "${PAUSE_SEC:-20}"
    done
  done
done
log "matrix finished. Analyse with: python3 $HERE/analyze.py $OUT_ROOT"
