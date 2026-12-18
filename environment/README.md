# Panduan Setup Environment Kubernetes Kind 4-Node (`environment/`)

Direktori ini menyediakan konfigurasi kluster **Kubernetes-in-Docker (Kind) 4-node** serta skrip dan panduan langkah-demi-langkah untuk membangun seluruh prasyarat infrastruktur kluster agar arsitektur di [`../app-architecture/`](../app-architecture/) dan eksperimen di [`../experiments/`](../experiments/) dapat disimulasikan dan direproduksi secara konsisten dari nol.

---

## 1. Arsitektur & Spesifikasi Testbed Aktual Penelitian

Seluruh **170 run eksperimen referensi** pada [`../experiments/results/`](../experiments/results/) dieksekusi di atas topologi **2 mesin terpisah** (*Cluster Host* dan *Remote Load Generator Client*) untuk mencegah interferensi CPU antara generator beban dan pod aplikasi.

```mermaid
flowchart LR
    subgraph ClientHost["Mesin Klien Load Generator (8 vCPU, ~8 GB RAM)"]
        LG["Open-Loop Loadgen (Python 3.10 + aiohttp 3.12)"]
        KCTL["kubectl + SSH Tunnel (:16443)"]
    end

    subgraph ClusterHost["Mesin Host Cluster Kind (4 vCPU, 16 GB RAM, Linux 6.1)"]
        subgraph KindNet["Kind 4-Node Cluster (Kubernetes v1.37.0, containerd 2.3.4)"]
            CP["Node 1: control-plane<br/>Label: ingress-ready=true, master=true<br/>Port 80/443 -> NGINX Ingress Controller"]
            W1["Node 2: worker<br/>Label: worker=true"]
            W2["Node 3: worker2<br/>Label: worker=true"]
            W3["Node 4: worker3<br/>Label: worker=true"]
        end
        Addons["Cluster Add-ons:<br/>• NGINX Ingress + Gateway API CRDs<br/>• kube-prometheus-stack (ns: monitoring)<br/>• Linkerd Service Mesh + Viz<br/>• metrics-server"]
    end

    LG -->|"HTTP :80 (bench.<HOST_IP>.sslip.io)"| CP
    LG -->|"HTTP :80 (prometheus.<HOST_IP>.sslip.io)"| CP
    KCTL -.->|"SSH Tunnel -> API Server :16443"| CP
    CP --> W1
    CP --> W2
    CP --> W3
```

### Tabel Spesifikasi Lingkungan Aktual (Berdasarkan Snapshot [`environment.txt`](../experiments/results/02-main-openloop-matrix/environment.txt))

| Komponen | Spesifikasi Aktual Penelitian | Syarat Minimal Reproduksi |
|---|---|---|
| **Host Cluster Kind** | Linux 64-bit (`kernel 6.1.0-54-amd64`), **4 vCPU**, **16 GB RAM** | Linux, $\ge$ 4 vCPU, $\ge$ 16 GB RAM (lebih besar lebih baik untuk mengurangi *host CPU contention*) |
| **Topologi Node Kind** | **4 node container**: `1 control-plane` + `3 worker` (`172.18.0.0/16`) | Identik via [`kind-cluster-config.yaml`](./kind-cluster-config.yaml) |
| **Versi Kubernetes & Runtime** | Server `v1.37.0`, Client `v1.37.1`, OS Node `Debian GNU/Linux 13 (trixie)`, `containerd://2.3.4` | Kubernetes **$\ge 1.33$** *(wajib untuk Tier 3 in-place pod resize `pods/resize`)* |
| **Ingress & Routing** | `ingress-nginx` (Kind provider, port host `80/443`, metrik `:10254`) + wildcard DNS `sslip.io` | Sama (port `80` bebas pada host cluster) |
| **Monitoring & Observabilitas** | `kube-prometheus-stack` (Helm release `monitoring`, namespace `monitoring`) + Grafana | Sama — orchestrator membaca DNS internal `monitoring-kube-prometheus-prometheus.monitoring.svc.cluster.local:9090` |
| **Service Mesh** | Linkerd (`edge` channel) + Linkerd Viz + `PodMonitor` `linkerd-proxies` | Linkerd + Viz aktif sebelum deploy namespace `benchmark-env` |
| **Resource Metrics (HPA)** | `metrics-server` dengan flag `--kubelet-insecure-tls` | Wajib untuk menjalankan baseline `B1-hpa-cpu` |
| **Mesin Klien Load Generator** | Linux (WSL2 kernel `6.18`), **8 vCPU**, **~8 GB RAM**, Python `3.10.12`, `aiohttp 3.12.15` | Mesin terpisah, Python $\ge 3.9$, `aiohttp >= 3.9,<4` |
| **Image Aplikasi & Data** | `postgres:15-alpine`, `redis:7-alpine`, `edoburu/pgbouncer`, `quay.io/keycloak/keycloak:24.0.5`, + 4 image lokal (`app-backend`, `app-worker`, `app-frontend`, `holistic-orchestrator`) | Dibangun lokal lalu di-load via `kind load docker-image` |

> [!IMPORTANT]
> **Peran 4 Node & Batasan *Single-Host Kind*:**
> 1. Pada [`kind-cluster-config.yaml`](./kind-cluster-config.yaml), terdapat **4 node**: 1 node `control-plane` (bertugas menjalankan Kubernetes control plane dan **NGINX Ingress Controller** lewat label `ingress-ready=true`) serta 3 node `worker` (menjalankan seluruh pod microservices, database, monitoring, dan Linkerd). Jika Anda ingin keempat node (termasuk `control-plane`) ikut menampung pod aplikasi, jalankan skrip setup dengan `ALLOW_CP_SCHEDULING=true` atau hapus taint `node-role.kubernetes.io/control-plane:NoSchedule`.
> 2. Karena keempat node Kind berupa container Docker di atas **satu host fisik**, seluruh node berbagi CPU, memori, dan I/O disk host. Pantau metrik `NODE_CPU_UTILIZATION` pada hasil eksperimen untuk mengaudit batas saturasi host.

---

## 2. Prasyarat CLI di Mesin Host Cluster

Daftar lengkap perkakas, versi minimal, port host, dan perintah cek cepat terdokumentasi di **[`requirements.txt`](./requirements.txt)**. Ringkasan perkakas wajib sebelum menjalankan [`scripts/setup-all.sh`](./scripts/setup-all.sh):
* **Docker Engine** (`>= 24.0`, daemon aktif dan user memiliki izin menjalankan `docker`)
* **Kind** (`>= v0.27.0` atau versi yang mendukung image node Kubernetes `>= v1.33`)
* **`kubectl`** (`>= v1.33.0`, sepadan dengan versi kluster)
* **Helm v3** (`>= v3.12.0`)
* **`curl`** & **`bash >= 4.0`**
* **Linkerd CLI** *(otomatis diunduh oleh `setup-all.sh` bila belum tersedia)*

---

## 3. Cara Cepat (Otomatis 1 Perintah)

Jalankan skrip bootstrap [`scripts/setup-all.sh`](./scripts/setup-all.sh) dari root `clean-project/`:

```bash
# Gunakan HOST_IP=127.0.0.1 untuk simulasi lokal di 1 mesin,
# atau IP LAN/publik host cluster jika load generator dijalankan dari mesin terpisah.
HOST_IP=127.0.0.1 CLUSTER_NAME=benchmark-cluster ./environment/scripts/setup-all.sh
```

Jika versi CLI `kind` Anda secara default membuat Kubernetes `< 1.33`, pin image node secara eksplisit:

```bash
KIND_NODE_IMAGE=kindest/node:v1.33.0 \
HOST_IP=127.0.0.1 \
CLUSTER_NAME=benchmark-cluster \
./environment/scripts/setup-all.sh
```

Opsi kustomisasi lain pada `scripts/setup-all.sh`:
* `ALLOW_CP_SCHEDULING=true` — menghapus taint `control-plane` sehingga pod aplikasi juga dapat dijadwalkan di node `control-plane`.
* `INSTALL_LINKERD=false` / `INSTALL_PROMETHEUS=false` / `INSTALL_METRICS_SRV=false` — melewati komponen tertentu bila ingin simulasi ringan tanpa observabilitas penuh.

---

## 4. Panduan Manual Langkah-demi-Langkah

Bila Anda ingin memasang setiap komponen secara manual (atau pada cluster Kubernetes non-Kind seperti `kubeadm`/`k3s`), jalankan urutan berikut:

```bash
export CLUSTER_NAME=benchmark-cluster
export HOST_IP=<IP_HOST_CLUSTER_ANDA>   # contoh: 127.0.0.1 atau 192.168.1.50
```

### Langkah 1 — Membuat Cluster Kind 4-Node
```bash
sudo sysctl -w fs.inotify.max_user_instances=512
sudo sysctl -w fs.inotify.max_user_watches=524288

kind create cluster \
  --name "$CLUSTER_NAME" \
  --config environment/kind-cluster-config.yaml

kubectl wait --for=condition=Ready nodes --all --timeout=180s
kubectl get nodes -o wide
```

> **Catatan versi Kubernetes:** Periksa `kubectl version`. Jika versi server `< 1.33`, fitur Tier 3 *in-place resize* (`pods/resize`) tidak aktif; ganti `TIER3_MODE=inplace` menjadi `TIER3_MODE=disabled` pada konfigurasi di `experiments/src/openloop-matrix/configs/`.

### Langkah 2 — Instalasi NGINX Ingress Controller & Gateway API CRDs
```bash
kubectl apply -f https://raw.githubusercontent.com/kubernetes/ingress-nginx/main/deploy/static/provider/kind/deploy.yaml
kubectl -n ingress-nginx wait --for=condition=ready pod \
  --selector=app.kubernetes.io/component=controller --timeout=180s

# Ekspos port metrik NGINX Ingress (10254) untuk Prometheus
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

# Gateway API Standard CRDs (prasyarat Linkerd)
kubectl apply -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.2.1/standard-install.yaml
```

### Langkah 3 — Instalasi Prometheus & Grafana (`kube-prometheus-stack`)
```bash
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm repo update

kubectl create namespace monitoring --dry-run=client -o yaml | kubectl apply -f -
helm upgrade --install monitoring prometheus-community/kube-prometheus-stack \
  --namespace monitoring

kubectl -n monitoring rollout status deployment/monitoring-kube-prometheus-operator --timeout=240s

# Ekspos Prometheus & Grafana via sslip.io + ServiceMonitor ingress-nginx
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
```

### Langkah 4 — Instalasi Linkerd Service Mesh & Viz
```bash
curl --proto '=https' --tlsv1.2 -sSfL https://run.linkerd.io/install-edge | sh
export PATH="$HOME/.linkerd2/bin:$PATH"

linkerd check --pre
linkerd install --crds | kubectl apply -f -
linkerd install | kubectl apply -f -
linkerd check

linkerd viz install | kubectl apply -f -
linkerd viz check
```

### Langkah 5 — Instalasi `metrics-server` (Prasyarat Baseline HPA `B1-hpa-cpu`)
```bash
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
kubectl -n kube-system patch deployment metrics-server --type=json \
  -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'

kubectl -n kube-system rollout status deployment/metrics-server --timeout=180s
kubectl top nodes
```

---

## 5. Penyiapan Klien Remote Load Generator (Disarankan untuk Eksperimen Valid)

Agar eksekusi beban 1.000 RPS tidak merebut CPU dari host Kind:
1. Di **mesin klien**, jalankan kernel TCP tuning dan pasang dependensi Python:
   ```bash
   ./experiments/src/loadgen/client-tuning.sh
   pip install -r experiments/src/requirements-loadgen.txt
   ```
2. Di **host cluster**, cek port API server Kind (sesuai `kind-cluster-config.yaml`, port default adalah `16443`):
   ```bash
   docker port "${CLUSTER_NAME}-control-plane" 6443
   ```
3. Di **mesin klien**, buka SSH tunnel ke API server Kind, salin `~/.kube/config` dari host cluster, pastikan `server: https://127.0.0.1:16443`, lalu verifikasi:
   ```bash
   ssh -N -L 16443:127.0.0.1:16443 <user>@<HOST_IP> &
   kubectl get nodes
   ```

---

## 6. Verifikasi & Penghapusan Cluster

### Daftar Cek Kesiapan Environment
```bash
kubectl get nodes -o wide                                   # 4 node Ready (1 control-plane + 3 worker)
kubectl top nodes                                           # metrics-server aktif
kubectl -n ingress-nginx get pods                           # NGINX Ingress Running
kubectl -n monitoring get pods                              # Prometheus & Grafana Running
linkerd check && linkerd viz check                          # Service mesh sehat
curl -s "http://prometheus.${HOST_IP}.sslip.io/-/ready"     # Prometheus reachable
```

### Langkah Berikutnya
Setelah seluruh cek di atas lulus, lanjutkan deploy aplikasi pada [`../app-architecture/README.md`](../app-architecture/README.md) menggunakan [`../experiments/src/deploy/deploy.sh`](../experiments/src/deploy/deploy.sh).

### Menghapus Cluster Kind
```bash
CLUSTER_NAME=benchmark-cluster ./environment/scripts/teardown-cluster.sh
```
