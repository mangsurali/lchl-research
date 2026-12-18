# Arsitektur Aplikasi Microservices Benchmark & Holistic Orchestrator (`app-architecture/`)

Direktori ini memuat seluruh kode sumber arsitektur aplikasi microservices multi-tier, **Holistic Adaptive Cloud Orchestrator**, konfigurasi *Docker Compose*, dan **satu sumber kebenaran (*single source of truth*) manifest Kubernetes aplikasi** untuk lingkungan kluster Kind 4-node ([`../environment/`](../environment/)) pada namespace `benchmark-env`.

---

## 1. Arsitektur Microservices, Service Mesh & Orchestrator

```mermaid
flowchart TD
    Client["Client / Open-Loop Load Generator"]

    subgraph K8s["Kubernetes Namespace: benchmark-env (Linkerd Injected)"]
        Ingress["NGINX Ingress Gateway (:80)"]

        subgraph ControlLayer["Autonomous Control & Admission Proxy Tier"]
            Orch["Holistic Adaptive Cloud Orchestrator (Go)<br/>MAPE-K Engine (Tier 1–4) + Reverse Proxy (:8080, :9090)"]
        end

        subgraph FrontendLayer["Frontend Tier"]
            Frontend["Next.js 14 App Router (2 Replicas)<br/>Interactive Benchmark Studio (:3000)"]
        end

        subgraph AuthLayer["Identity Tier"]
            Keycloak["Keycloak 24 (:8080)<br/>Realm: benchmark-realm"]
        end

        subgraph CoreAPILayer["Core API Tier"]
            Backend["App Backend API (Go 1.22+)<br/>CPU Limit: 500m · Replicas: 2–8 (:8080)"]
        end

        subgraph WorkerLayer["Asynchronous Worker Tier"]
            Worker["Background Worker Engine (Go 1.22+)<br/>Redis Stream Batch Processor · Replicas: 2–10 (:9090)"]
        end

        subgraph DataLayer["Data & Caching Tier"]
            Redis["Redis 7 (Streams + Cache + Distributed Locks :6379)"]
            PgBouncer["PgBouncer Pooler (Transaction Mode :6432)<br/>+ pgbouncer-exporter (:9127)"]
            Postgres["PostgreSQL 15 StatefulSet (app_db & keycloak_db :5432)<br/>+ pg_stat_statements + postgres-exporter (:9187)"]
        end
    end

    Client --> Ingress
    Ingress -->|"/api/*"| Orch
    Ingress -->|"/"| Frontend
    Ingress -->|"/auth, /realms"| Keycloak

    Orch -->|"Admit / Fast-429 Shed"| Backend
    Orch -.->|"Tier 1 Scale (K8s API)"| Backend
    Orch -.->|"Tier 1 Scale (K8s API)"| Worker
    Orch -.->|"Tier 2 SET default_pool_size"| PgBouncer
    Orch -.->|"Tier 3 In-Place Resize"| Postgres

    Backend -->|JWT JWKS| Keycloak
    Backend -->|Cache / Lock / XADD| Redis
    Backend -->|ACID SQL| PgBouncer

    Worker -->|XREADGROUP| Redis
    Worker -->|Batch FOR UPDATE| PgBouncer
    PgBouncer --> Postgres
```

Spesifikasi rinci arsitektur **MAPE-K** dan eskalasi **Tier 1–4** tersedia di [docs/orchestrator-architecture.md](./docs/orchestrator-architecture.md).

---

## 2. Daftar Layanan & Direktori Kode Sumber

| Direktori | Bahasa / Stack | Peran dalam Penelitian |
|---|---|---|
| [`backend/`](./backend/) | Go 1.22+ | Core REST API dengan 9 endpoint heterogen (Ultra-Light, Cache-Aside, Multi-Table ACID, Hot-SKU Pessimistic Lock, Async Redis Stream, PBKDF2 CPU-Bound, Heavy Analytics I/O). |
| [`worker/`](./worker/) | Go 1.22+ | Consumer group `benchmark_group` yang membaca Redis Stream `stream:orders:process` secara batch (`COUNT 20`) dan melakukan commit transaksi `SELECT ... FOR UPDATE` ke PostgreSQL melalui PgBouncer. |
| [`orchestrator/`](./orchestrator/) | Go 1.22+ | **Holistic Adaptive Cloud Orchestrator**: reverse proxy admission control + loop kendali MAPE-K setiap 2 detik (mode `passthrough`, `parallel`, `tiered`) dengan logging JSON (`DECISION {...}`) dan ekspor metrik Prometheus. |
| [`frontend/`](./frontend/) | Next.js 14 (TypeScript) | Dashboard interaktif untuk inspeksi endpoint, parameter beban, dan pemantauan metrik real-time. |
| [`autoscaler/`](./autoscaler/) | Go 1.22+ | Prototipe historis *latency-based horizontal autoscaler* (disertakan secara opsional di `k8s/optional/latency-autoscaler.yaml`). |
| [`k8s/`](./k8s/) | Kubernetes YAML | Manifest aplikasi terkonsolidasi `00` s.d. `11` + `optional/`, skema inisialisasi DB (`database/init.sql`), dan realm Keycloak (`keycloak/benchmark-realm.json`). *(Konfigurasi kluster Kind 4-node berada di [`../environment/kind-cluster-config.yaml`](../environment/kind-cluster-config.yaml)).* |
| [`scripts/smoke-test-local.sh`](./scripts/smoke-test-local.sh) | Bash | Uji fungsional cepat 9 endpoint terhadap instalasi lokal (`docker-compose`). |

---

## 3. Skema Database Ringkas (`app_db`)

```mermaid
erDiagram
    PRODUCTS ||--o{ ORDER_ITEMS : "contains"
    PRODUCTS ||--o{ STOCK_AUDIT_LEDGER : "audited_in"
    ORDERS ||--|{ ORDER_ITEMS : "has"
    ORDERS ||--o{ STOCK_AUDIT_LEDGER : "triggers"

    PRODUCTS {
        int id PK
        varchar sku UK "SKU-0001 (Hot SKU)"
        varchar name
        int stock_quantity "Check >= 0"
        numeric unit_price
        int version
        timestamptz created_at
    }
    ORDERS {
        int id PK
        varchar user_id
        varchar status
        numeric total_amount
        timestamptz created_at
    }
    ORDER_ITEMS {
        int id PK
        int order_id FK
        int product_id FK
        int quantity
        numeric unit_price
    }
    STOCK_AUDIT_LEDGER {
        int id PK
        int product_id FK
        int order_id FK
        int delta
        varchar reason
        timestamptz created_at
    }
```

Database awal di-seed dengan **100 produk** (termasuk Hot SKU `id=1` dan `id=3` dengan stok `500.000`) dan **30.000 baris transaksi historis** agar query analitik dan `VACUUM`/`pg_stat_statements` mencerminkan beban realistis (lihat [k8s/database/init.sql](./k8s/database/init.sql)).

---

## 4. Endpoint API Benchmark Utama

| Endpoint | Method | Pola Beban | Karakteristik Bottleneck |
|---|---|---|---|
| `/healthz` | `GET` | Ultra-Light | Baseline jaringan & proxy Linkerd |
| `/api/v1/ping` | `GET` | Ultra-Light Auth | Validasi JWT / Dev Token |
| `/api/v1/products/:id` | `GET` | Read / Cache-Aside | Redis hit vs PostgreSQL read fallback |
| `/api/v1/orders/my-history` | `GET` | Indexed Read | Query historis terindeks |
| **`/api/v1/orders`** | `POST` | **Standard ACID** | Transaksi multi-tabel (`UPDATE products`, `INSERT orders/order_items/stock_audit_ledger`) — dominan **PgBouncer pool & PostgreSQL row-lock** |
| **`/api/v1/orders/sync`** | `POST` | **Sync Lock Contention** | Distributed Redis lock + `SELECT ... FOR UPDATE` pada Hot SKU 1 — memicu `HTTP 409` saat kolisi |
| **`/api/v1/orders/async`** | `POST` | **Async Queue Pipeline** | Producer `XADD` ke Redis Stream (`HTTP 202`) + batch consumer `app-worker` — dominan **edge concurrency & batch `FOR UPDATE` antar-worker** |
| `/api/v1/compute/hash-verify` | `POST` | Heavy CPU | PBKDF2 compute-bound untuk uji CFS throttling |
| `/api/v1/analytics/reports` | `GET` | Heavy I/O | Window join agregat atas 30k+ baris order |

---

## 5. Indeks Manifest Kubernetes Aplikasi (`k8s/`)

Seluruh manifest di `k8s/` diaplikasikan secara deterministik ke kluster Kind 4-node ([`../environment/`](../environment/)) oleh [`../experiments/src/deploy/deploy.sh`](../experiments/src/deploy/deploy.sh):

| File Manifest | Komponen | Keterangan |
|---|---|---|
| `00-namespace.yaml` | Namespace | `benchmark-env` dengan anotasi `linkerd.io/inject: enabled` |
| `01-postgres.yaml` | PostgreSQL 15 | StatefulSet + `pg_stat_statements`, `track_io_timing=on`, `resizePolicy: NotRequired`, sidecar `postgres-exporter` |
| `02-pgbouncer.yaml` | PgBouncer (`pool=25`) | Default untuk Tahap 1A (`baseline/pool-25`) & titik awal `openloop-matrix` Tier 2 |
| `02-pgbouncer-pool100.yaml` | PgBouncer (`pool=100`) | Varian `default_pool_size=100` untuk Tahap 1B (`baseline/pool-100`) |
| `03-redis.yaml` | Redis 7 | In-memory cache, distributed lock, & Streams + `redis-exporter` |
| `04-keycloak.yaml` | Keycloak 24 | Identity Provider (`benchmark-realm`) |
| `05-app-backend.yaml` | Backend API | 2 replika awal, CPU request `100m` / limit `500m` |
| `06-app-worker.yaml` | Async Worker | 2 replika awal, CPU request `150m` / limit `500m` |
| `07-app-frontend-template.yaml` | Frontend Studio | Template dengan placeholder `HOST_IP` |
| `08-holistic-orchestrator.yaml` | Orchestrator | RBAC (termasuk `pods/resize`), Service, Deployment (mode `tiered` default) |
| `09-ingress-template.yaml` | NGINX Ingress | Template `bench.HOST_IP.sslip.io` (routing `/api` melalui `holistic-orchestrator`) |
| `10-telemetry-monitors.yaml` | PodMonitors | Scraping eksportir Postgres, PgBouncer, Redis, Backend, Worker, dan Orchestrator |
| `11-linkerd-podmonitor.yaml` | Linkerd Monitor | Scraping metrik sidecar Linkerd di namespace `benchmark-env` |
| `optional/*.yaml` | Opsional | `app-backend-hpa.yaml` & `latency-autoscaler.yaml` (komponen historis) |

---

## 6. Simulasi & Deployment pada Environment Kind 4-Node

Seluruh arsitektur microservices ini dirancang berjalan di atas kluster **Kind 4-node (1 `control-plane` + 3 `worker`)** dengan NGINX Ingress, `kube-prometheus-stack`, Linkerd Service Mesh, dan `metrics-server` yang didefinisikan di [`../environment/`](../environment/).

### Langkah 1 — Siapkan Kluster Kind 4-Node & Add-on
Dari direktori root `clean-project/`:
```bash
# Default: 1 control-plane (menjalankan NGINX Ingress) + 3 worker (menjalankan pod aplikasi)
HOST_IP=127.0.0.1 CLUSTER_NAME=benchmark-cluster ./environment/scripts/setup-all.sh

# Opsional: gunakan Kubernetes >= 1.33 secara eksplisit agar Tier 3 pods/resize aktif,
# atau tambahkan ALLOW_CP_SCHEDULING=true bila ingin control-plane ikut menampung pod aplikasi.
```
Lihat spesifikasi lengkap testbed, instalasi manual, dan konfigurasi SSH tunnel klien remote pada [`../environment/README.md`](../environment/README.md).

### Langkah 2 — Build Image, Load ke Kind, & Deploy Manifest (`00` s.d. `11`)
```bash
cd experiments/src
HOST_IP=127.0.0.1 CLUSTER_NAME=benchmark-cluster PGBOUNCER_POOL=25 ./deploy/deploy.sh
```
Skrip `deploy.sh` otomatis membangun 4 image lokal (`app-backend`, `app-worker`, `app-frontend`, `holistic-orchestrator`), memuatnya ke kluster Kind via `kind load docker-image`, mengaplikasikan seluruh manifest `app-architecture/k8s/00..11`, dan mengaktifkan ekstensi `pg_stat_statements` di `app_db`.

### Langkah 3 — Verifikasi 10 Endpoint melalui Ingress Gateway
```bash
cd experiments/src
HOST_IP=127.0.0.1 ./deploy/test.sh
```
Akses endpoint setelah deploy berhasil:
* **Unified Gateway:** `http://bench.<HOST_IP>.sslip.io/`
* **Frontend Studio:** `http://bench-frontend.<HOST_IP>.sslip.io/`
* **Backend API (Direct):** `http://bench-backend.<HOST_IP>.sslip.io/`
* **Keycloak:** `http://bench-keycloak.<HOST_IP>.sslip.io/`

---

## 7. Uji Cepat Lokal (Docker Compose) & Unit Test Go

Untuk pengembangan atau verifikasi fungsional ringan tanpa kluster Kubernetes/Kind:

### Uji Cepat via Docker Compose
```bash
cd app-architecture
docker compose up -d --build
./scripts/smoke-test-local.sh http://localhost:8080
```

### Menjalankan Unit Test Layanan Go
```bash
(cd app-architecture/backend && go test ./...)
(cd app-architecture/worker && go build ./...)
(cd app-architecture/orchestrator && go test ./...)
(cd app-architecture/autoscaler && go test ./...)
```
