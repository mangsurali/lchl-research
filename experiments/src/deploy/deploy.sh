#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
APP_DIR=$(CDPATH= cd -- "$ROOT_DIR/../../app-architecture" && pwd)
K8S_DIR="$APP_DIR/k8s"
ENV_FILE="$ROOT_DIR/config/environment.env"

# Environment precedence: caller > environment.env > default
CALLER_HOST_IP="${HOST_IP:-}"
CALLER_CLUSTER_NAME="${CLUSTER_NAME:-}"
CALLER_NAMESPACE="${NAMESPACE:-}"
CALLER_PGBOUNCER_POOL="${PGBOUNCER_POOL:-}"

[ -f "$ENV_FILE" ] && . "$ENV_FILE"

HOST_IP="${CALLER_HOST_IP:-${HOST_IP:-127.0.0.1}}"
CLUSTER_NAME="${1:-${CALLER_CLUSTER_NAME:-${CLUSTER_NAME:-benchmark-cluster}}}"
NAMESPACE="${CALLER_NAMESPACE:-${NAMESPACE:-benchmark-env}}"
PGBOUNCER_POOL="${CALLER_PGBOUNCER_POOL:-${PGBOUNCER_POOL:-25}}"
SKIP_BUILD="${SKIP_BUILD:-false}"
SKIP_LOAD="${SKIP_LOAD:-false}"
DEPLOY_AUTOSCALER="${DEPLOY_AUTOSCALER:-false}"

case "$PGBOUNCER_POOL" in
  25)  PGBOUNCER_MANIFEST="$K8S_DIR/02-pgbouncer.yaml" ;;
  100) PGBOUNCER_MANIFEST="$K8S_DIR/02-pgbouncer-pool100.yaml" ;;
  *)   echo "Error: Unsupported PGBOUNCER_POOL='$PGBOUNCER_POOL' (use 25 or 100)" >&2; exit 1 ;;
esac

echo "================================================================="
echo " Deploying Microservices Benchmark Suite (app-architecture)"
echo " Cluster Target   : $CLUSTER_NAME"
echo " Namespace        : $NAMESPACE"
echo " HOST_IP          : $HOST_IP"
echo " PgBouncer Pool   : $PGBOUNCER_POOL ($PGBOUNCER_MANIFEST)"
echo " Deploy Autoscaler: $DEPLOY_AUTOSCALER"
echo "================================================================="

# -------------------------------------------------------------
# 1. Build Container Images
# -------------------------------------------------------------
if [ "$SKIP_BUILD" != "true" ]; then
  echo "\n=== [1/4] Building Container Images ==="
  echo "--> Building app-backend:latest..."
  docker build -t app-backend:latest "$APP_DIR/backend"

  echo "--> Building app-worker:latest..."
  docker build -t app-worker:latest "$APP_DIR/worker"

  echo "--> Building app-frontend:latest..."
  docker build -t app-frontend:latest "$APP_DIR/frontend"

  echo "--> Building holistic-orchestrator:latest (bottleneck-aware tiered escalation)..."
  docker build -t holistic-orchestrator:latest "$APP_DIR/orchestrator"

  if [ "$DEPLOY_AUTOSCALER" = "true" ]; then
    echo "--> Building latency-autoscaler:latest (optional historical prototype)..."
    docker build -t latency-autoscaler:latest "$APP_DIR/autoscaler"
  fi
else
  echo "\n=== [1/4] Skipping container image build (SKIP_BUILD=true) ==="
fi

# -------------------------------------------------------------
# 2. Load Images into Kind Cluster
# -------------------------------------------------------------
if [ "$SKIP_LOAD" != "true" ]; then
  echo "\n=== [2/4] Loading Images to Kind Cluster: $CLUSTER_NAME ==="
  echo "--> Loading app-backend:latest..."
  kind load docker-image app-backend:latest --name "$CLUSTER_NAME"

  echo "--> Loading app-worker:latest..."
  kind load docker-image app-worker:latest --name "$CLUSTER_NAME"

  echo "--> Loading app-frontend:latest..."
  kind load docker-image app-frontend:latest --name "$CLUSTER_NAME"

  echo "--> Loading holistic-orchestrator:latest..."
  kind load docker-image holistic-orchestrator:latest --name "$CLUSTER_NAME"

  if [ "$DEPLOY_AUTOSCALER" = "true" ]; then
    echo "--> Loading latency-autoscaler:latest..."
    kind load docker-image latency-autoscaler:latest --name "$CLUSTER_NAME"
  fi

  echo "--> Loading cached infrastructure & exporter images (if present locally)..."
  kind load docker-image edoburu/pgbouncer:latest --name "$CLUSTER_NAME" 2>/dev/null || true
  kind load docker-image prometheuscommunity/pgbouncer-exporter:latest --name "$CLUSTER_NAME" 2>/dev/null || true
  kind load docker-image redis:7-alpine --name "$CLUSTER_NAME" 2>/dev/null || true
  kind load docker-image oliver006/redis_exporter:latest --name "$CLUSTER_NAME" 2>/dev/null || true
  kind load docker-image quay.io/keycloak/keycloak:24.0.5 --name "$CLUSTER_NAME" 2>/dev/null || true
else
  echo "\n=== [2/4] Skipping image loading into Kind cluster (SKIP_LOAD=true) ==="
fi

# -------------------------------------------------------------
# 3. Apply Kubernetes Manifests in Deterministic Order
# -------------------------------------------------------------
echo "\n=== [3/4] Applying Kubernetes Manifests & Waiting for Health Rollout ==="

echo "--> 1. Applying Namespace ($NAMESPACE)..."
kubectl apply -f "$K8S_DIR/00-namespace.yaml"

echo "--> 2. Applying PostgreSQL StatefulSet & Seed Data..."
kubectl apply -f "$K8S_DIR/01-postgres.yaml"
kubectl -n "$NAMESPACE" rollout status statefulset/postgres --timeout=180s

echo "--> 2b. Ensuring pg_stat_statements extension is enabled in app_db..."
kubectl -n "$NAMESPACE" exec -i postgres-0 -c postgres -- \
  psql -U postgres -d app_db -c "CREATE EXTENSION IF NOT EXISTS pg_stat_statements;" >/dev/null 2>&1 || true

echo "--> 3. Applying PgBouncer Connection Pooler (pool_size=$PGBOUNCER_POOL)..."
kubectl apply -f "$PGBOUNCER_MANIFEST"
kubectl -n "$NAMESPACE" rollout status deployment/pgbouncer --timeout=120s

echo "--> 4. Applying Redis Caching & Streams..."
kubectl apply -f "$K8S_DIR/03-redis.yaml"
kubectl -n "$NAMESPACE" rollout status deployment/redis --timeout=60s

echo "--> 5. Applying Keycloak Identity Provider..."
kubectl apply -f "$K8S_DIR/04-keycloak.yaml"
kubectl -n "$NAMESPACE" rollout status deployment/keycloak --timeout=300s

echo "--> 6. Applying Core Golang Backend API..."
kubectl apply -f "$K8S_DIR/05-app-backend.yaml"
kubectl -n "$NAMESPACE" rollout status deployment/app-backend --timeout=120s

echo "--> 7. Applying Asynchronous Worker Engine..."
kubectl apply -f "$K8S_DIR/06-app-worker.yaml"
kubectl -n "$NAMESPACE" rollout status deployment/app-worker --timeout=120s

echo "--> 8. Applying Next.js Frontend Console..."
sed "s/HOST_IP/$HOST_IP/g" "$K8S_DIR/07-app-frontend-template.yaml" | kubectl apply -f -
kubectl -n "$NAMESPACE" rollout status deployment/app-frontend --timeout=120s

echo "--> 8b. Applying Holistic Orchestrator (admission proxy + MAPE-K loop; Ingress /api routes through it)..."
kubectl apply -f "$K8S_DIR/08-holistic-orchestrator.yaml"
kubectl -n "$NAMESPACE" rollout status deployment/holistic-orchestrator --timeout=120s

if [ "$DEPLOY_AUTOSCALER" = "true" ]; then
  echo "--> 8c. Applying Optional Latency Autoscaler..."
  kubectl apply -f "$K8S_DIR/optional/latency-autoscaler.yaml"
  kubectl -n "$NAMESPACE" rollout status deployment/latency-autoscaler --timeout=120s
fi

echo "--> 9. Applying NGINX Ingress Routing..."
sed "s/HOST_IP/$HOST_IP/g" "$K8S_DIR/09-ingress-template.yaml" | kubectl apply -f -

if [ -f "$K8S_DIR/11-linkerd-podmonitor.yaml" ]; then
  echo "--> 10. Applying Linkerd PodMonitor in monitoring namespace..."
  kubectl apply -f "$K8S_DIR/11-linkerd-podmonitor.yaml" || echo "Warning: Linkerd PodMonitor not applied (monitoring CRD missing?)."
fi

if [ -f "$K8S_DIR/10-telemetry-monitors.yaml" ]; then
  echo "--> 11. Applying Telemetry PodMonitors (Postgres, PgBouncer, Redis, Backend, Worker, Orchestrator)..."
  kubectl apply -f "$K8S_DIR/10-telemetry-monitors.yaml" || echo "Warning: Telemetry PodMonitors not applied (monitoring CRD missing?)."
fi

# -------------------------------------------------------------
# 4. Summary & Verification Instructions
# -------------------------------------------------------------
echo "\n================================================================="
echo " Deployment Completed Successfully!"
echo "================================================================="
echo " Cluster Name     : $CLUSTER_NAME"
echo " Namespace        : $NAMESPACE"
echo " HOST_IP          : $HOST_IP"
echo " PgBouncer Pool   : $PGBOUNCER_POOL"
echo " "
echo " Access Endpoints :"
echo " - Unified Gateway: http://bench.$HOST_IP.sslip.io/"
echo " - Frontend Studio: http://bench-frontend.$HOST_IP.sslip.io/"
echo " - Backend API    : http://bench-backend.$HOST_IP.sslip.io/"
echo " - Keycloak       : http://bench-keycloak.$HOST_IP.sslip.io/"
echo " "
echo " Verification Command:"
echo "   HOST_IP=$HOST_IP ./test.sh"
echo "================================================================="
