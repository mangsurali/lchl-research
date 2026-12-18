#!/usr/bin/env bash
# ==============================================================================
# Bootstrap Environment Kind 4-Node untuk Reproduksi Eksperimen Microservices
# ------------------------------------------------------------------------------
# Membuat cluster Kind (1 control-plane + 3 worker) dan memasang seluruh
# infrastruktur pendukung yang dibutuhkan app-architecture/ & experiments/:
#   1. Kind 4-Node Cluster (kind-cluster-config.yaml)
#   2. NGINX Ingress Controller (Kind provider) + Metrics Service + Gateway API CRDs
#   3. kube-prometheus-stack (Prometheus + Grafana) + Ingress + ServiceMonitor
#   4. Linkerd Service Mesh + Linkerd Viz + PodMonitor linkerd-proxies
#   5. metrics-server (--kubelet-insecure-tls, prasyarat baseline B1-hpa-cpu)
#
# Penggunaan:
#   HOST_IP=127.0.0.1 CLUSTER_NAME=benchmark-cluster ./environment/scripts/setup-all.sh
#
# Opsi environment variable:
#   CLUSTER_NAME          Nama cluster Kind (default: benchmark-cluster)
#   HOST_IP               IP host untuk wildcard DNS sslip.io (default: 127.0.0.1)
#   KIND_NODE_IMAGE       Opsional pin image node Kind (mis. kindest/node:v1.33.0)
#   GATEWAY_API_VERSION   Versi Gateway API CRDs (default: v1.2.1)
#   INSTALL_LINKERD       true|false (default: true)
#   INSTALL_PROMETHEUS    true|false (default: true)
#   INSTALL_METRICS_SRV   true|false (default: true)
#   ALLOW_CP_SCHEDULING   true|false — hapus taint control-plane agar bisa ikut
#                         menjalankan workload aplikasi (default: false)
# ==============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ENV_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
KIND_CONFIG="$ENV_DIR/kind-cluster-config.yaml"

CLUSTER_NAME="${CLUSTER_NAME:-benchmark-cluster}"
HOST_IP="${HOST_IP:-127.0.0.1}"
KIND_NODE_IMAGE="${KIND_NODE_IMAGE:-}"
GATEWAY_API_VERSION="${GATEWAY_API_VERSION:-v1.2.1}"
INSTALL_LINKERD="${INSTALL_LINKERD:-true}"
INSTALL_PROMETHEUS="${INSTALL_PROMETHEUS:-true}"
INSTALL_METRICS_SRV="${INSTALL_METRICS_SRV:-true}"
ALLOW_CP_SCHEDULING="${ALLOW_CP_SCHEDULING:-false}"

if [ -d "${HOME}/.linkerd2/bin" ]; then
  export PATH="${HOME}/.linkerd2/bin:${PATH}"
fi

step() {
  printf '\n=================================================================\n'
  printf ' [%s] %s\n' "$1" "$2"
  printf '=================================================================\n'
}

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "ERROR: perintah '$1' tidak ditemukan di PATH." >&2; exit 1; }
}

echo "================================================================="
echo " Setup Environment Kind 4-Node (1 Control-Plane + 3 Worker)"
echo " Cluster Name        : $CLUSTER_NAME"
echo " HOST_IP (sslip.io)  : $HOST_IP"
echo " Kind Config         : $KIND_CONFIG"
echo " Kind Node Image     : ${KIND_NODE_IMAGE:-<default kind CLI>}"
echo " Allow CP Scheduling : $ALLOW_CP_SCHEDULING"
echo "================================================================="

# ------------------------------------------------------------------------------
# 0. Cek Prasyarat
# ------------------------------------------------------------------------------
step "0/6" "Memeriksa Prasyarat CLI & Docker"
for cmd in docker kind kubectl helm curl; do
  need "$cmd"
done
docker info >/dev/null 2>&1 || { echo "ERROR: Docker daemon tidak aktif." >&2; exit 1; }
echo "Seluruh prasyarat dasar tersedia."

# ------------------------------------------------------------------------------
# 1. Buat Cluster Kind 4-Node
# ------------------------------------------------------------------------------
step "1/6" "Membuat Cluster Kind 4-Node ($CLUSTER_NAME)"
if kind get clusters 2>/dev/null | grep -qx "$CLUSTER_NAME"; then
  echo "Cluster '$CLUSTER_NAME' sudah ada; menggunakan cluster yang ada."
  kubectl config use-context "kind-${CLUSTER_NAME}" >/dev/null
else
  # Naikkan batas inotify kernel Linux agar 4 node Kind + banyak pod tidak kehabisan file descriptor
  sudo sysctl -w fs.inotify.max_user_instances=512 2>/dev/null || true
  sudo sysctl -w fs.inotify.max_user_watches=524288 2>/dev/null || true

  if [ -n "$KIND_NODE_IMAGE" ]; then
    kind create cluster --name "$CLUSTER_NAME" --config "$KIND_CONFIG" --image "$KIND_NODE_IMAGE"
  else
    kind create cluster --name "$CLUSTER_NAME" --config "$KIND_CONFIG"
  fi
fi

kubectl wait --for=condition=Ready nodes --all --timeout=180s
if [ "$ALLOW_CP_SCHEDULING" = "true" ]; then
  echo "--> Menghapus taint control-plane agar keempat node dapat menjalankan pod aplikasi..."
  kubectl taint nodes --all node-role.kubernetes.io/control-plane- 2>/dev/null || true
fi
kubectl get nodes -o wide

# ------------------------------------------------------------------------------
# 2. Instal NGINX Ingress Controller + Metrics + Gateway API CRDs
# ------------------------------------------------------------------------------
step "2/6" "Memasang NGINX Ingress Controller (Kind) & Gateway API CRDs"
kubectl apply -f https://raw.githubusercontent.com/kubernetes/ingress-nginx/main/deploy/static/provider/kind/deploy.yaml
kubectl -n ingress-nginx wait --for=condition=ready pod \
  --selector=app.kubernetes.io/component=controller --timeout=180s

kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Service
metadata:
  name: ingress-nginx-controller-metrics
  namespace: ingress-nginx
  labels:
    app.kubernetes.io/name: ingress-nginx
    app.kubernetes.io/component: controller
spec:
  selector:
    app.kubernetes.io/name: ingress-nginx
    app.kubernetes.io/component: controller
  ports:
    - name: metrics
      port: 10254
      targetPort: 10254
EOF

kubectl apply -f "https://github.com/kubernetes-sigs/gateway-api/releases/download/${GATEWAY_API_VERSION}/standard-install.yaml"

# ------------------------------------------------------------------------------
# 3. Instal kube-prometheus-stack (Prometheus + Grafana)
# ------------------------------------------------------------------------------
if [ "$INSTALL_PROMETHEUS" = "true" ]; then
  step "3/6" "Memasang kube-prometheus-stack (namespace: monitoring)"
  helm repo add prometheus-community https://prometheus-community.github.io/helm-charts 2>/dev/null || true
  helm repo update

  kubectl create namespace monitoring --dry-run=client -o yaml | kubectl apply -f -
  helm upgrade --install monitoring prometheus-community/kube-prometheus-stack \
    --namespace monitoring

  kubectl -n monitoring rollout status deployment/monitoring-kube-prometheus-operator --timeout=240s

  kubectl apply -f - <<EOF
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: prometheus
  namespace: monitoring
spec:
  ingressClassName: nginx
  rules:
    - host: prometheus.${HOST_IP}.sslip.io
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: monitoring-kube-prometheus-prometheus
                port:
                  number: 9090
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: grafana
  namespace: monitoring
spec:
  ingressClassName: nginx
  rules:
    - host: grafana.${HOST_IP}.sslip.io
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: monitoring-grafana
                port:
                  number: 80
---
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: ingress-nginx
  namespace: monitoring
  labels:
    release: monitoring
spec:
  namespaceSelector:
    matchNames:
      - ingress-nginx
  selector:
    matchLabels:
      app.kubernetes.io/name: ingress-nginx
      app.kubernetes.io/component: controller
  endpoints:
    - port: metrics
      path: /metrics
      interval: 5s
EOF
else
  step "3/6" "Melewati instalasi Prometheus (INSTALL_PROMETHEUS=false)"
fi

# ------------------------------------------------------------------------------
# 4. Instal Linkerd Service Mesh & Viz
# ------------------------------------------------------------------------------
if [ "$INSTALL_LINKERD" = "true" ]; then
  step "4/6" "Memasang Linkerd Service Mesh & Viz"
  if ! command -v linkerd >/dev/null 2>&1; then
    echo "--> Mengunduh Linkerd CLI (edge channel)..."
    curl --proto '=https' --tlsv1.2 -sSfL https://run.linkerd.io/install-edge | sh
    export PATH="${HOME}/.linkerd2/bin:${PATH}"
  fi

  linkerd check --pre
  linkerd install --crds | kubectl apply -f -
  if ! kubectl -n linkerd get deployment linkerd-destination >/dev/null 2>&1; then
    linkerd install | kubectl apply -f -
  fi
  linkerd check

  if ! kubectl -n linkerd-viz get deployment web >/dev/null 2>&1; then
    linkerd viz install | kubectl apply -f -
  fi
  kubectl -n linkerd-viz rollout status deployment/web --timeout=180s
  kubectl -n linkerd-viz rollout status deployment/metrics-api --timeout=180s

  if kubectl get crd podmonitors.monitoring.coreos.com >/dev/null 2>&1; then
    kubectl apply -f - <<'EOF'
apiVersion: monitoring.coreos.com/v1
kind: PodMonitor
metadata:
  name: linkerd-proxies
  namespace: monitoring
  labels:
    release: monitoring
spec:
  namespaceSelector:
    any: true
  selector:
    matchLabels:
      linkerd.io/control-plane-ns: linkerd
  podMetricsEndpoints:
    - port: linkerd-admin
      path: /metrics
      interval: 10s
      scrapeTimeout: 10s
EOF
  fi
else
  step "4/6" "Melewati instalasi Linkerd (INSTALL_LINKERD=false)"
fi

# ------------------------------------------------------------------------------
# 5. Instal metrics-server (Wajib untuk Baseline B1-hpa-cpu)
# ------------------------------------------------------------------------------
if [ "$INSTALL_METRICS_SRV" = "true" ]; then
  step "5/6" "Memasang metrics-server (Kind insecure-tls patch)"
  kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
  if ! kubectl -n kube-system get deployment metrics-server -o jsonpath='{.spec.template.spec.containers[0].args}' | grep -q kubelet-insecure-tls; then
    kubectl -n kube-system patch deployment metrics-server --type=json \
      -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'
  fi
  kubectl -n kube-system rollout status deployment/metrics-server --timeout=180s
else
  step "5/6" "Melewati instalasi metrics-server (INSTALL_METRICS_SRV=false)"
fi

# ------------------------------------------------------------------------------
# 6. Ringkasan & Verifikasi
# ------------------------------------------------------------------------------
step "6/6" "Setup Environment Kind Selesai!"
kubectl version --short 2>/dev/null || kubectl version
kubectl get nodes -o wide
kubectl top nodes 2>/dev/null || echo "Info: tunggu ~30 detik hingga metrics-server mulai melaporkan 'kubectl top nodes'."

echo ""
echo "Endpoint Observabilitas:"
echo "  - Prometheus : http://prometheus.${HOST_IP}.sslip.io/"
echo "  - Grafana    : http://grafana.${HOST_IP}.sslip.io/"
echo ""
echo "Langkah Selanjutnya (Deploy Arsitektur Aplikasi):"
echo "  cd experiments/src"
echo "  HOST_IP=${HOST_IP} CLUSTER_NAME=${CLUSTER_NAME} ./deploy/deploy.sh"
echo "  HOST_IP=${HOST_IP} ./deploy/test.sh"
