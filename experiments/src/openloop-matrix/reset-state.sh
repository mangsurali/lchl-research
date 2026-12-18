#!/usr/bin/env bash
# Return the cluster to an identical starting state before every run.
#   usage: reset-state.sh <config.env>
#
# Steps: remove autoscalers -> neutralize orchestrator (passthrough) -> restore
# Postgres limits -> reset DB + stats -> flush Redis -> restart PgBouncer (pool
# back to 25), backend & worker (2 replicas) -> apply target orchestrator config
# -> attach baseline HPA if requested -> settle.
#
# Historical note (Paper Section VI-C & VI-G):
# The archived 80-run dataset in results/02-main-openloop-matrix/ was collected
# before step 2 (neutralizing the previous orchestrator to passthrough prior to
# PgBouncer restart) was added, which produced 4 post-P0 runs starting at pool=50.
# This script fixes that ordering race for all future reproductions.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
. "$HERE/lib.sh"
CFG=${1:?usage: reset-state.sh configs/<id>.env}
. "$CFG"

log "reset for $CONFIG_ID"

# 1. autoscalers off
k delete hpa --all --ignore-not-found >/dev/null
k delete deployment latency-autoscaler --ignore-not-found >/dev/null

# 2. neutralize previous orchestrator before resetting PgBouncer (prevents
#    stale control cycles from mutating the fresh PgBouncer pool during rollout)
k set env deployment/holistic-orchestrator ORCH_MODE=passthrough CONFIG_ID="reset-passthrough" >/dev/null
k rollout restart deployment/holistic-orchestrator >/dev/null
wait_rollout deployment/holistic-orchestrator

# 3. Postgres back to nominal limits (1000m / 1Gi). If a previous run used
#    TIER3_MODE=restart the StatefulSet template was changed: patch it back.
k patch statefulset postgres --type=strategic -p \
  '{"spec":{"template":{"spec":{"containers":[{"name":"postgres","resources":{"limits":{"cpu":"1000m","memory":"1Gi"},"requests":{"cpu":"300m","memory":"512Mi"}}}]}}}}' >/dev/null
wait_rollout statefulset/postgres 300s
POD=$(pg_pod)
CUR=$(k get pod "$POD" -o jsonpath={.spec.containers[0].resources.limits.cpu})
if [ "$CUR" != "1000m" ] && [ "$CUR" != "1" ]; then
  log "postgres pod CPU limit is $CUR (in-place resize left over) -> resizing back"
  k patch pod "$POD" --subresource resize --type=strategic -p \
    '{"spec":{"containers":[{"name":"postgres","resources":{"limits":{"cpu":"1000m"},"requests":{"cpu":"300m"}}}]}}' >/dev/null \
    || k delete pod "$POD"
  wait_rollout statefulset/postgres 300s
fi

# 4. database content + statistics
psql_app < "$HERE/sql/reset-app-db.sql" >/dev/null

# 5. Redis: drop stream backlog, cached products and order hashes
k exec -i deploy/redis -c redis -- redis-cli FLUSHDB >/dev/null

# 6. restart stateful middle tier and app (fresh pool=25, fresh consumer group)
k rollout restart deployment/pgbouncer deployment/app-worker deployment/app-backend >/dev/null
k scale deployment/app-backend --replicas=2 >/dev/null
k scale deployment/app-worker --replicas=2 >/dev/null
wait_rollout deployment/pgbouncer
wait_rollout deployment/app-backend
wait_rollout deployment/app-worker

# 7. orchestrator target configuration for this run (restarted for clean state)
# shellcheck disable=SC2086
k set env deployment/holistic-orchestrator $ORCH_ENV CONFIG_ID="$CONFIG_ID" >/dev/null
k rollout restart deployment/holistic-orchestrator >/dev/null
wait_rollout deployment/holistic-orchestrator

# 8. baseline-specific autoscaler
case "${HPA:-none}" in
  cpu) $KUBECTL apply -f - < "$HERE/k8s/hpa-cpu.yaml" >/dev/null ;;
  none) ;;
  *) log "unknown HPA=$HPA"; exit 1 ;;
esac

# 9. settle: let caches, JIT and Prometheus rate windows calm down
sleep "${SETTLE_SEC:-45}"
log "reset done"
