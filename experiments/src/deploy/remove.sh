#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
APP_DIR=$(CDPATH= cd -- "$ROOT_DIR/../../app-architecture" && pwd)
ENV_FILE="$ROOT_DIR/config/environment.env"

# Environment precedence: caller > environment.env > default
CALLER_NAMESPACE="${NAMESPACE:-}"
[ -f "$ENV_FILE" ] && . "$ENV_FILE"

NAMESPACE="${CALLER_NAMESPACE:-${NAMESPACE:-benchmark-env}}"

echo "================================================================="
echo " Removing Microservices Benchmark Stack"
echo " Target Namespace: $NAMESPACE"
echo "================================================================="

echo "--> 1. Deleting Ingress Gateway (if exists)..."
kubectl -n "$NAMESPACE" delete ingress benchmark-gateway --ignore-not-found

if [ -f "$APP_DIR/k8s/11-linkerd-podmonitor.yaml" ]; then
  echo "--> 2. Deleting Linkerd PodMonitor (if exists)..."
  kubectl delete -f "$APP_DIR/k8s/11-linkerd-podmonitor.yaml" --ignore-not-found || true
fi

echo "--> 3. Deleting Namespace '$NAMESPACE' and all contained resources..."
kubectl delete namespace "$NAMESPACE" --ignore-not-found

echo "--> 4. Waiting for Namespace '$NAMESPACE' termination..."
while kubectl get namespace "$NAMESPACE" >/dev/null 2>&1; do
  echo "    Waiting for namespace $NAMESPACE to terminate..."
  sleep 2
done

echo "================================================================="
echo " Cleanup completed. Namespace '$NAMESPACE' removed."
echo "================================================================="
