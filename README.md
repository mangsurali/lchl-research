# Reproducibility Package: Surge Bottleneck Characterization & Tiered Admission Control for Kubernetes Microservices

Repositori **`clean-project/`** ini merupakan paket reproduksibilitas mandiri (*self-contained*) yang diselaraskan penuh dengan paper ***Low CPU, High Latency: An Empirical Characterization of Surge Bottlenecks and Tiered Admission Control for Kubernetes Microservices***.

Seluruh konfigurasi kluster Kind 4-node, kode aplikasi 7 komponen, *bottleneck-aware tiered orchestrator* (Go, MAPE-K), harness eksperimen, dataset aktual (**170 run**: 90 run pilot *closed-loop* + 80 run matriks *open-loop*), skrip reproduksi tabel/grafik paper, dan 7 Jupyter Notebook analisis tersusun rapi dalam 3 direktori utama.

---

## 1. Pertanyaan Penelitian (Selaras Paper Section I)

* **RQ1:** Di mana latensi menumpuk selama lonjakan (*flash-crowd surge*), dan mengapa *CPU-based autoscaling* (Kubernetes HPA) gagal menanganinya?
* **RQ2:** Bagaimana hubungan ukuran *connection pool* PgBouncer, *admission control*, dan jumlah replika terhadap *row-lock waiting*, *goodput*, dan *tail latency* ketika bottleneck berada pada satu *hot row*?
* **RQ3:** Apakah eskalasi bertingkat (*bottleneck-aware tiered escalation*) meningkatkan *goodput* dan *tail latency* dibandingkan *static deployment* (`B0`), CPU HPA (`B1`), dan desain paralel lama (`P0`), serta tier mana yang benar-benar berkontribusi?

---

## 2. Struktur Direktori

```text
clean-project/
├── README.md                                  # Panduan utama & quickstart end-to-end
├── .gitignore
├── environment/                               # [1] Setup infrastruktur kluster Kind 4-node
│   ├── README.md                              # Spesifikasi testbed aktual, panduan otomatis & manual
│   ├── requirements.txt                       # Daftar prasyarat CLI/sistem sebelum setup Kind
│   ├── kind-cluster-config.yaml               # 1 control-plane (ingress-ready) + 3 worker
│   └── scripts/
│       ├── setup-all.sh                       # Bootstrap 1 perintah (Kind, Ingress, Prometheus, Linkerd, metrics-server)
│       └── teardown-cluster.sh                # Hapus kluster Kind secara bersih
│
├── app-architecture/                          # [2] Aplikasi microservices 7 komponen & manifest K8s
│   ├── README.md                              # Arsitektur, ERD, API, simulasi Kind, & Docker Compose
│   ├── docs/orchestrator-architecture.md      # Spesifikasi teknis Holistic Adaptive Cloud Orchestrator
│   ├── backend/                               # Go Core API (ACID, Sync Lock, Async Producer, CPU/IO)
│   ├── worker/                                # Go Redis Stream Batch Consumer
│   ├── frontend/                              # Next.js 14 Interactive Benchmark Studio
│   ├── orchestrator/                          # Go Bottleneck-Aware Tiered Orchestrator (Tier 1–4, ~2.300 LOC)
│   ├── autoscaler/                            # Go Latency Autoscaler (prototipe historis)
│   ├── k8s/                                   # Manifest Kubernetes aplikasi (00..11 + optional/)
│   └── scripts/smoke-test-local.sh            # Verifikasi lokal cepat
│
└── experiments/                               # [3] Paket eksperimen: 3 direktori sejajar
    ├── README.md                              # Panduan operasional pilot, matriks utama & reproduksi paper
    ├── src/                                   # Kode reproduksi, harness & generator tabel/grafik paper
    │   ├── OPENLOOP_PROTOCOL.md               # Protokol eksperimen Open-Loop Matrix & ablasi
    │   ├── requirements-loadgen.txt           # Dependensi mesin load generator (aiohttp)
    │   ├── requirements-analysis.txt          # Dependensi analisis notebook & grafik paper
    │   ├── config/                            # environment.env, experiment.env
    │   ├── deploy/                            # deploy.sh, test.sh, remove.sh, pg-tunnel.sh
    │   ├── loadgen/                           # loadgen.py (open-loop aiohttp), client-tuning.sh
    │   ├── collectors/                        # collect.py, collect-metrics.sh, queries/metrics.env
    │   ├── pilot-closed-loop/                 # run-experiment.sh, run-order-spectrum-test.sh, run-all.sh
    │   ├── scenarios/                         # 2 skenario utama openloop-order-*, 3 skenario pilot, & extra/
    │   └── openloop-matrix/                   # run-matrix.sh, reset-state.sh, configs/, k8s/, sql/, analyze.py, make_figures.py
    ├── results/                               # Dataset aktual (170 run, ~815 MB) — 2 studi selaras paper
    │   ├── README.md
    │   ├── 01-pilot-closed-loop/              # Studi 1 (Section IV-D): 90 run
    │   │   ├── baseline-pool-25/              # 30 run (pool=25)
    │   │   ├── baseline-pool-100/             # 30 run (pool=100)
    │   │   └── parallel-orchestrator/         # 30 run (parallel mode)
    │   └── 02-main-openloop-matrix/           # Studi 2 (Section V–VI): 80 run (ACID & Async, 8 config × 5 rep)
    └── notebooks/                             # Analisis Jupyter Notebook 1-ke-1 dengan results/
        ├── README.md
        ├── analisa-final.md                   # Laporan sintesis 170 run (sinkron penuh dengan paper)
        ├── 01-pilot-closed-loop/{baseline-pool-25,baseline-pool-100,parallel-orchestrator}/
        └── 02-main-openloop-matrix/{acid-baselines-vs-proposed,acid-ablation,async-baselines-vs-proposed,async-ablation}/
```

---

## 3. Ringkasan Environment & Spesifikasi Testbed Aktual

Eksperimen 170 run pada repositori ini dijalankan pada topologi **kluster Kind 4-node (1 `control-plane` + 3 `worker`)** dengan mesin klien *load generator* terpisah:

| Komponen | Lingkungan Aktual Penelitian | Rujukan |
|---|---|---|
| **Host Kluster Kind** | Linux `6.1`, **4 vCPU**, **15,6 GiB RAM** (`Debian 13`) — 4 node container Kind (`1 control-plane + 3 worker`) | [`environment/README.md`](./environment/README.md) |
| **Kubernetes & Runtime** | Kubernetes **`v1.37.0`**, `containerd://2.3` (syarat Tier 3 *in-place resize*: K8s **$\ge 1.33$**) | [`environment/kind-cluster-config.yaml`](./environment/kind-cluster-config.yaml) |
| **Cluster Add-ons** | NGINX Ingress (Kind), `kube-prometheus-stack` (`monitoring`), Linkerd + Viz, `metrics-server` | [`environment/scripts/setup-all.sh`](./environment/scripts/setup-all.sh) |
| **Klien Load Generator** | Mesin terpisah 8-core (WSL2), Python `3.10`, `aiohttp 3.12`, SSH tunnel API `:16443` | [`experiments/src/loadgen/client-tuning.sh`](./experiments/src/loadgen/client-tuning.sh) |

---

## 4. Alur Cepat Reproduksi End-to-End

### Langkah 1 — Setup Kluster Kind 4-Node (di Host Cluster)
```bash
export HOST_IP=<IP_HOST_CLUSTER_ANDA>      # 127.0.0.1 untuk lokal atau IP LAN untuk remote
export CLUSTER_NAME=benchmark-cluster

HOST_IP=$HOST_IP CLUSTER_NAME=$CLUSTER_NAME ./environment/scripts/setup-all.sh
```

### Langkah 2 — Build & Deploy Arsitektur Aplikasi (di Host Cluster)
```bash
cd experiments/src
HOST_IP=$HOST_IP CLUSTER_NAME=$CLUSTER_NAME PGBOUNCER_POOL=25 ./deploy/deploy.sh
HOST_IP=$HOST_IP ./deploy/test.sh
```
Seluruh 10 endpoint pada `deploy/test.sh` harus berstatus `PASS`. Lihat detail arsitektur di [`app-architecture/README.md`](./app-architecture/README.md).

### Langkah 3 — Menjalankan Eksperimen Open-Loop Matrix (di Mesin Klien)
Pasang dependensi Python (`pip install -r experiments/src/requirements-loadgen.txt`), jalankan *smoke test* (±10 menit), lalu eksekusi matriks 80 run (8 konfigurasi × 2 skenario × 5 repetisi):
```bash
cd experiments/src

# 1. Smoke test cepat (2 run)
HOST_IP=$HOST_IP REPS=1 \
  SCENARIOS="openloop-order-standard-acid" \
  CONFIGS="B0-static P1-orch-tiered" \
  MATRIX_ID=smoke \
  ./openloop-matrix/run-matrix.sh

# 2. Matriks eksperimen penuh (80 run, mendukung resume otomatis)
HOST_IP=$HOST_IP REPS=5 MATRIX_ID=matrix-$(date +%Y%m%d) \
  ./openloop-matrix/run-matrix.sh
```

---

## 5. Reproduksi Langsung Tabel & 5 Grafik Paper (Tanpa Cluster)

Seluruh angka **Table VIII–IX**, uji permutasi + Cliff's $\delta$ (`tests.csv`), korelasi Spearman *tie-adjusted*, serta **5 grafik PDF paper (Fig. 2–6)** dapat diregenerasi langsung dari dataset arsip [`experiments/results/02-main-openloop-matrix/`](./experiments/results/02-main-openloop-matrix/):

```bash
# 1. Regenerasi runs.csv, summary.csv/md, tests.csv (termasuk P1 vs A1-A4), & table_results.tex
python3 experiments/src/openloop-matrix/analyze.py \
  experiments/results/02-main-openloop-matrix \
  --slo-ms 1000 --include-all --out-dir /tmp/paper-repro

# 2. Regenerasi 5 grafik PDF paper (Fig. 2-6) + verifikasi Spearman tie-adjusted
pip install -r experiments/src/requirements-analysis.txt
python3 experiments/src/openloop-matrix/make_figures.py \
  experiments/results/02-main-openloop-matrix \
  /tmp/paper-repro/runs.csv \
  /tmp/paper-repro/figures
```

Untuk audit interaktif 170 run melalui Jupyter Notebook:
* **Laporan Sintesis 170 Run (Sinkron Paper):** [`experiments/notebooks/analisa-final.md`](./experiments/notebooks/analisa-final.md)
* **Panduan Dataset & Eksperimen:** [`experiments/README.md`](./experiments/README.md) · [`experiments/results/README.md`](./experiments/results/README.md) · [`experiments/notebooks/README.md`](./experiments/notebooks/README.md)

> [!NOTE]
> **Catatan Publikasi Git / Arsip Data:** Direktori `experiments/results/` berisi 170 run lengkap (~815 MB, file terbesar `4,86 MB`). Untuk publikasi ke GitHub, gunakan **Git LFS** (`git lfs track "experiments/results/**/requests.csv"`) atau arsipkan `results/` ke Zenodo/OSF sambil menyimpan kode `environment/`, `app-architecture/`, `experiments/src/`, dan `experiments/notebooks/` di Git.
