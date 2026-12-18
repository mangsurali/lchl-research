#!/usr/bin/env bash
# Shared helpers for the open-loop experiment matrix.
# The matrix runs on the LOAD-GENERATOR (client) machine and needs kubectl
# access to the Kubernetes cluster. For a remote Kind cluster, create an SSH
# tunnel to the Kind API server:
#   ssh -N -L 16443:127.0.0.1:<kind-api-port> <user>@<CLUSTER_HOST_IP>
# and point your kubeconfig server to https://127.0.0.1:16443 (see ../OPENLOOP_PROTOCOL.md).
# KUBECTL can point to a specific context, e.g. KUBECTL="kubectl --context kind-benchmark-cluster".
NS=${NAMESPACE:-benchmark-env}
KUBECTL=${KUBECTL:-kubectl}

k() { $KUBECTL -n "$NS" "$@"; }
log() { printf '[%s] %s\n' "$(date -u +%H:%M:%S)" "$*"; }

pg_pod() { k get pod -l app=postgres -o jsonpath={.items[0].metadata.name}; }

psql_app() {  # usage: psql_app < file.sql
  k exec -i "$(pg_pod)" -c postgres -- psql -U postgres -d app_db -q -v ON_ERROR_STOP=1
}

pgb_admin() {  # usage: pgb_admin < commands
  k exec -i "$(pg_pod)" -c postgres -- psql "postgresql://postgres:postgres@pgbouncer:6432/pgbouncer" -q
}

wait_rollout() { k rollout status "$1" --timeout="${2:-180s}"; }
