#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
EXP_DIR=${1:?Usage: $0 /path/to/result/experiment-id [APP_NAME]}
APP=${2-}

# Save caller overrides BEFORE sourcing experiment.env
CALLER_HOST_IP="${HOST_IP:-}"
CALLER_PROM="${PROMETHEUS_URL:-}"
CALLER_NS="${NAMESPACE:-}"

ENV_FILE="$ROOT_DIR/config/experiment.env"
[ -f "$ENV_FILE" ] && . "$ENV_FILE"

HOST_IP="${CALLER_HOST_IP:-${HOST_IP:-127.0.0.1}}"
if [ -n "$CALLER_PROM" ]; then
  PROMETHEUS_URL="$CALLER_PROM"
elif [ -n "$CALLER_HOST_IP" ]; then
  PROMETHEUS_URL="http://prometheus.${HOST_IP}.sslip.io"
else
  PROMETHEUS_URL="${PROMETHEUS_URL:-http://prometheus.${HOST_IP}.sslip.io}"
fi
NAMESPACE="${CALLER_NS:-${NAMESPACE:-benchmark-env}}"

[ -f "$EXP_DIR/measurement-window.env" ] || { echo "Missing $EXP_DIR/measurement-window.env" >&2; exit 1; }
[ -f "$EXP_DIR/workload.csv" ] || { echo "Missing $EXP_DIR/workload.csv" >&2; exit 1; }
[ -f "$EXP_DIR/metadata.json" ] || { echo "Missing $EXP_DIR/metadata.json" >&2; exit 1; }

set -- python3 "$ROOT_DIR/collectors/collect.py" \
  --experiment "$EXP_DIR" \
  --prometheus-url "$PROMETHEUS_URL" \
  --namespace "$NAMESPACE" \
  --queries "$ROOT_DIR/collectors/queries/metrics.env"

[ -n "$APP" ] && set -- "$@" --app "$APP"
"$@"
