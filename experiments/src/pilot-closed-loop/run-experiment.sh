#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
EXP_ROOT=$(CDPATH= cd -- "$ROOT_DIR/.." && pwd)
CONFIG="$ROOT_DIR/config/experiment.env"

# Determine Scenario File
SCENARIO_INPUT=${1:-multi-phase-surge}
case "$SCENARIO_INPUT" in
    /*) SCENARIO="$SCENARIO_INPUT" ;;
    *.env) SCENARIO="$ROOT_DIR/$SCENARIO_INPUT" ;;
    *)
      if [ -f "$ROOT_DIR/scenarios/${SCENARIO_INPUT}.env" ]; then
        SCENARIO="$ROOT_DIR/scenarios/${SCENARIO_INPUT}.env"
      else
        SCENARIO="$ROOT_DIR/scenarios/extra/${SCENARIO_INPUT}.env"
      fi
      ;;
esac

[ -f "$CONFIG" ] || { echo "Error: Missing $CONFIG" >&2; exit 1; }
[ -f "$SCENARIO" ] || { echo "Error: Missing scenario: $SCENARIO" >&2; exit 1; }

# Environment precedence: caller > scenario.env > experiment.env > default
CALLER_HOST_IP="${HOST_IP:-}"
CALLER_TARGET_URL="${TARGET_URL:-}"
CALLER_REPLICATE="${REPLICATE:-}"
CALLER_NAMESPACE="${NAMESPACE:-}"
CALLER_PROM="${PROMETHEUS_URL:-}"

. "$CONFIG"
. "$SCENARIO"

[ -n "$CALLER_HOST_IP" ] && HOST_IP="$CALLER_HOST_IP"
[ -n "$CALLER_REPLICATE" ] && REPLICATE="$CALLER_REPLICATE"
[ -n "$CALLER_NAMESPACE" ] && NAMESPACE="$CALLER_NAMESPACE"

HOST_IP=${HOST_IP:-127.0.0.1}
if [ -n "$CALLER_PROM" ]; then
  PROMETHEUS_URL="$CALLER_PROM"
elif [ -n "$CALLER_HOST_IP" ]; then
  PROMETHEUS_URL="http://prometheus.${HOST_IP}.sslip.io"
else
  PROMETHEUS_URL="${PROMETHEUS_URL:-http://prometheus.${HOST_IP}.sslip.io}"
fi

# Re-evaluate TARGET_HOST if HOST_IP was overridden by caller and scenario used bench.*
if [ -n "$CALLER_HOST_IP" ]; then
  TARGET_HOST="bench.${HOST_IP}.sslip.io"
else
  TARGET_HOST=${TARGET_HOST:-bench.${HOST_IP}.sslip.io}
fi
TARGET_PATH=${TARGET_PATH:-/api/v1/orders/sync}
if [ -n "$CALLER_TARGET_URL" ]; then
  TARGET_URL="$CALLER_TARGET_URL"
else
  TARGET_URL="${TARGET_SCHEME:-http}://${TARGET_HOST}${TARGET_PATH}"
fi
TARGET_METHOD=${TARGET_METHOD:-POST}
PAYLOAD=${PAYLOAD:-'{"items":[{"product_id":1,"quantity":1}]}'}
REPLICATE=${REPLICATE:-1}
PROFILE=${PROFILE:-multi-phase-surge}

STAMP=$(date -u +%Y%m%dT%H%M%SZ)
# RESULTS_ROOT and EXPERIMENT_TAG let openloop-matrix/run-matrix.sh place runs cleanly;
# standalone invocations write to ../results/custom-runs/ so archived reference data stays intact.
EXPERIMENT_ID="${EXPERIMENT_TAG:+${EXPERIMENT_TAG}-}${PROFILE}-${STAMP}-r${REPLICATE}"
RESULTS_ROOT=${RESULTS_ROOT:-$EXP_ROOT/results/custom-runs}
OUT="$RESULTS_ROOT/$EXPERIMENT_ID"
mkdir -p "$OUT"

cp "$CONFIG" "$OUT/experiment.env"
cp "$SCENARIO" "$OUT/scenario.env"

LOG="$OUT/run.log"
{
  echo "started_utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "experiment_id=$EXPERIMENT_ID"
  echo "profile=$PROFILE"
  echo "target_url=$TARGET_URL"
  echo "target_method=$TARGET_METHOD"
} > "$LOG"

echo "================================================================="
echo " Starting Benchmark Experiment Harness"
echo " Experiment ID  : $EXPERIMENT_ID"
echo " Profile        : $PROFILE"
echo " Target Endpoint: $TARGET_URL [$TARGET_METHOD]"
echo " Result Output  : $OUT"
echo "================================================================="

# -------------------------------------------------------------
# 1. Acquire Authentication Bearer Token
# -------------------------------------------------------------
TOKEN=""
if [ "${USE_DEV_TOKEN:-true}" = "true" ] && [ -n "${DEV_TOKEN:-}" ]; then
  echo "--> Using Benchmark Dev Token: $DEV_TOKEN"
  TOKEN="$DEV_TOKEN"
else
  KEYCLOAK_TOKEN_URL=${KEYCLOAK_TOKEN_URL:-http://bench-keycloak.${HOST_IP}.sslip.io/realms/benchmark-realm/protocol/openid-connect/token}
  echo "--> Fetching OIDC Access Token from Keycloak: $KEYCLOAK_TOKEN_URL"
  TOKEN=$(curl -s -X POST "$KEYCLOAK_TOKEN_URL" \
    -H "Content-Type: application/x-www-form-urlencoded" \
    -d "client_id=${KEYCLOAK_CLIENT_ID:-next-client}" \
    -d "username=${KEYCLOAK_USERNAME:-tester}" \
    -d "password=${KEYCLOAK_PASSWORD:-password123}" \
    -d "grant_type=password" | grep -o '"access_token":"[^"]*' | cut -d'"' -f4 || echo "")

  if [ -z "$TOKEN" ]; then
    echo "Warning: Could not obtain token from Keycloak. Falling back to dev token."
    TOKEN="${DEV_TOKEN:-benchmark-dev-token}"
  else
    echo "--> OIDC Token acquired successfully."
  fi
fi

# -------------------------------------------------------------
# 2. Execute Open-Loop Workload Load Generator
# -------------------------------------------------------------
MEASUREMENT_START_EPOCH=$(date +%s)
echo "Measurement window starts: $MEASUREMENT_START_EPOCH"

EXTRA_ARGS=""
case "$PROFILE" in
  multi-phase-surge*)
    EXTRA_ARGS="--profile multi-phase-surge \
      --warmup-sec ${WARMUP_DURATION_SEC:-5} \
      --warmup-rps ${WARMUP_RPS:-5} \
      --step-spike-sec ${STEP_SPIKE_DURATION_SEC:-10} \
      --step-spike-rps ${STEP_SPIKE_RPS:-45} \
      --oscillation-sec ${OSCILLATION_DURATION_SEC:-12} \
      --oscillation-base-rps ${OSCILLATION_BASE_RPS:-20} \
      --oscillation-amp-rps ${OSCILLATION_AMPLITUDE_RPS:-10} \
      --oscillation-period-sec ${OSCILLATION_PERIOD_SEC:-4} \
      --super-spike-sec ${SUPER_SPIKE_DURATION_SEC:-8} \
      --super-spike-rps ${SUPER_SPIKE_RPS:-70} \
      --cooldown-sec ${COOLDOWN_DURATION_SEC:-5} \
      --cooldown-rps ${COOLDOWN_RPS:-5}"
    ;;
  constant)
    EXTRA_ARGS="--profile constant --rps ${RPS:-25} --duration ${DURATION:-30}"
    ;;
  ramp)
    EXTRA_ARGS="--profile ramp --start-rps ${START_RPS:-10} --end-rps ${END_RPS:-100} --duration ${DURATION:-60}"
    ;;
  burst)
    EXTRA_ARGS="--profile burst --base-rps ${BASE_RPS:-10} --burst-rps ${BURST_RPS:-80} \
      --burst-start ${BURST_START:-15} --burst-duration ${BURST_DURATION:-20} --duration ${DURATION:-60}"
    ;;
  *)
    EXTRA_ARGS="--profile multi-phase-surge"
    ;;
esac

# Open-loop generator: identical schedule for every configuration & replicate
# when ARRIVAL + LOADGEN_SEED match. Exit code 3 = generator fell behind schedule.
set +e
python3 "$ROOT_DIR/loadgen/loadgen.py" \
  --url "$TARGET_URL" \
  --method "$TARGET_METHOD" \
  --data "$PAYLOAD" \
  --header "Authorization: Bearer $TOKEN" \
  --timeout "${REQUEST_TIMEOUT:-5}" \
  --slo-ms "${SLO_MS:-1000}" \
  --arrival "${ARRIVAL:-uniform}" \
  --seed "${LOADGEN_SEED:-42}" \
  --max-inflight "${MAX_INFLIGHT:-20000}" \
  --sample-interval "${SAMPLE_INTERVAL:-1}" \
  --output "$OUT/workload.csv" \
  --requests-output "$OUT/requests.csv" \
  --summary-json "$OUT/summary.json" \
  $EXTRA_ARGS
LOADGEN_RC=$?
set -e
echo "loadgen_exit_code=$LOADGEN_RC" >> "$LOG"
if [ "$LOADGEN_RC" -eq 3 ]; then
  echo "WARNING: load generator fell behind schedule; inspect send_lag_ms before accepting this run." | tee -a "$LOG"
elif [ "$LOADGEN_RC" -ne 0 ]; then
  echo "ERROR: load generator failed with exit code $LOADGEN_RC" | tee -a "$LOG"
fi

MEASUREMENT_END_EPOCH=$(date +%s)
echo "Measurement window ends: $MEASUREMENT_END_EPOCH"

# -------------------------------------------------------------
# 3. Save Measurement Window & Comprehensive Metadata
# -------------------------------------------------------------
cat > "$OUT/measurement-window.env" <<EOF
EXPERIMENT_ID=$EXPERIMENT_ID
MEASUREMENT_START_EPOCH=$MEASUREMENT_START_EPOCH
MEASUREMENT_END_EPOCH=$MEASUREMENT_END_EPOCH
SAMPLE_INTERVAL=${SAMPLE_INTERVAL:-1}
EOF

python3 - "$OUT/metadata.json" <<PY
import json, platform, os
summary = {}
if os.path.exists("$OUT/summary.json"):
    with open("$OUT/summary.json") as sf:
        summary = json.load(sf)

meta = {
  "experiment_id": "$EXPERIMENT_ID",
  "profile": "$PROFILE",
  "target_url": "$TARGET_URL",
  "target_method": "$TARGET_METHOD",
  "host_ip": "$HOST_IP",
  "measurement_start_epoch": int("$MEASUREMENT_START_EPOCH"),
  "measurement_end_epoch": int("$MEASUREMENT_END_EPOCH"),
  "sample_interval_seconds": float("${SAMPLE_INTERVAL:-1}"),
  "replicate": int("${REPLICATE:-1}"),
  "config_id": "${CONFIG_ID:-}",
  "scenario": "${SCENARIO_NAME:-$SCENARIO_INPUT}",
  "loadgen": {"generator": "open-loop", "arrival": "${ARRIVAL:-uniform}", "seed": int("${LOADGEN_SEED:-42}"),
              "slo_ms": float("${SLO_MS:-1000}"), "timeout_s": float("${REQUEST_TIMEOUT:-5}"),
              "exit_code": int("$LOADGEN_RC")},
  "phases": {
    "warmup": {"sec": float("${WARMUP_DURATION_SEC:-5}"), "rps": float("${WARMUP_RPS:-5}")},
    "step_spike": {"sec": float("${STEP_SPIKE_DURATION_SEC:-10}"), "rps": float("${STEP_SPIKE_RPS:-45}")},
    "oscillation": {
      "sec": float("${OSCILLATION_DURATION_SEC:-12}"),
      "base_rps": float("${OSCILLATION_BASE_RPS:-20}"),
      "amp_rps": float("${OSCILLATION_AMPLITUDE_RPS:-10}"),
      "period_sec": float("${OSCILLATION_PERIOD_SEC:-4}")
    },
    "super_spike": {"sec": float("${SUPER_SPIKE_DURATION_SEC:-8}"), "rps": float("${SUPER_SPIKE_RPS:-70}")},
    "cooldown": {"sec": float("${COOLDOWN_DURATION_SEC:-5}"), "rps": float("${COOLDOWN_RPS:-5}")}
  },
  "application": {
    "target_service": "${APPLICATION_NAME:-app-backend}",
    "architecture": "${APPLICATION_ARCHITECTURE:-microservices}",
    "namespace": "${NAMESPACE:-benchmark-env}",
    "monitored_services": [
      "app-backend",
      "app-worker",
      "app-frontend",
      "holistic-orchestrator",
      "pgbouncer",
      "redis",
      "keycloak",
      "postgres"
    ],
    "target_replicas": int("${REPLICAS:-2}"),
    "cpu_request": "${CPU_REQUEST:-100m}",
    "cpu_limit": "${CPU_LIMIT:-500m}",
    "memory_request": "${MEMORY_REQUEST:-128Mi}",
    "memory_limit": "${MEMORY_LIMIT:-256Mi}"
  },
  "workload_summary": summary,
  "runtime": {"python": platform.python_version(), "platform": platform.platform()}
}
with open("$OUT/metadata.json", "w") as f:
    json.dump(meta, f, indent=2)
PY

# -------------------------------------------------------------
# 4. Prometheus Metrics Collection
# -------------------------------------------------------------
COOLDOWN_WAIT="${COOLDOWN_PROMETHEUS_WAIT:-15}"
echo "Waiting ${COOLDOWN_WAIT}s for Prometheus scrape intervals to align..."
sleep "$COOLDOWN_WAIT"

echo "Collecting disaggregated Prometheus metrics across namespace '$NAMESPACE' into $OUT/metrics/ ..."
PROMETHEUS_URL="$PROMETHEUS_URL" NAMESPACE="$NAMESPACE" HOST_IP="$HOST_IP" \
  "$ROOT_DIR/collectors/collect-metrics.sh" "$OUT" || {
  echo "Notice: Prometheus metrics could not be pulled (Prometheus might not be reachable at $PROMETHEUS_URL)."
}

echo "\n================================================================="
echo " Experiment Successfully Completed!"
echo " Results directory           : $OUT"
echo " Workload time-series        : $OUT/workload.csv"
echo " Multi-Service Tidy dataset  : $OUT/service_metrics.csv"
echo " Experiment metadata         : $OUT/metadata.json"
echo " Measurement window          : $OUT/measurement-window.env"
if [ -f "$OUT/combined.csv" ]; then
  echo " Combined Workload+Prom (Wide): $OUT/combined.csv"
fi
echo "================================================================="
