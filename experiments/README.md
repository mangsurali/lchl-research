# Direktori Eksperimen, Dataset Aktual & Notebook Analisis (`experiments/`)

Direktori ini menata seluruh artefak pengujian ke dalam **3 subdirektori sejajar** yang selaras 1-ke-1 dengan struktur dua studi pada paper (`Section IV-D` dan `Section V–VI`):

| Direktori | Peran | Isi Utama |
|---|---|---|
| **[`src/`](./src/)** | **Kode Reproduksi, Harness & Generator Tabel/Grafik Paper** | Terkelompok per peran: [`deploy/`](./src/deploy/), [`loadgen/`](./src/loadgen/), [`collectors/`](./src/collectors/), [`pilot-closed-loop/`](./src/pilot-closed-loop/), [`scenarios/`](./src/scenarios/), [`config/`](./src/config/), dan inti paper [`openloop-matrix/`](./src/openloop-matrix/) (`run-matrix.sh`, `reset-state.sh`, `analyze.py`, `make_figures.py`). |
| **[`results/`](./results/)** | **Dataset Hasil Pengetesan Aktual (170 Run)** | Dataset mentah & telemetri Prometheus (~815 MB), dikelompokkan persis mengikuti dua studi paper: [`01-pilot-closed-loop/`](./results/01-pilot-closed-loop/) (90 run) dan [`02-main-openloop-matrix/`](./results/02-main-openloop-matrix/) (80 run). |
| **[`notebooks/`](./notebooks/)** | **Analisis Jupyter Notebook per Studi** | 7 paket Jupyter Notebook terparameterisasi sejajar 1-ke-1 dengan `results/`, 79 grafik PNG 150 DPI, 28 CSV ringkas, dan laporan sintesis [analisa-final.md](./notebooks/analisa-final.md). |

---

## 1. Konfigurasi Awal Lingkungan (`src/config/`)

Sesuaikan variabel lingkungan melalui [`src/config/environment.env`](./src/config/environment.env) atau override langsung via CLI:
```bash
cd experiments/src
export HOST_IP=<IP_HOST_CLUSTER_ANDA>      # misal: 127.0.0.1 atau 192.168.1.50
export CLUSTER_NAME=<NAMA_CLUSTER_ANDA>    # misal: benchmark-cluster
```
Prioritas konfigurasi di seluruh skrip: **CLI (*caller*) $>$ `scenario.env` $>$ `config/experiment.env` / `config/environment.env` $>$ default (`127.0.0.1`)**.

---

## 2. Panduan Reproduksi Studi 1 & Studi 2

### Studi 1 — Pilot *Closed-Loop* Bereplikasi (`01-pilot-closed-loop/`, 90 Run — Section IV-D Paper)
Mereproduksi perbandingan terkontrol `pool=25` vs `pool=100` (*two-stage bottleneck migration*) dan mode orchestrator paralel pada 3 jalur order (`order-sync-lock`, `order-standard-acid`, `order-async-queue`):
```bash
cd experiments/src

# 1A. Baseline pool=25 (tanpa orchestrator)
HOST_IP=$HOST_IP CLUSTER_NAME=$CLUSTER_NAME PGBOUNCER_POOL=25 ./deploy/deploy.sh
kubectl -n benchmark-env set env deployment/holistic-orchestrator ORCH_MODE=passthrough
kubectl -n benchmark-env rollout status deployment/holistic-orchestrator
HOST_IP=$HOST_IP REPEATS=10 \
  RESULTS_ROOT=../results/custom-runs/pilot-pool-25 \
  ./pilot-closed-loop/run-order-spectrum-test.sh

# 1B. Baseline pool=100 (tanpa orchestrator)
HOST_IP=$HOST_IP CLUSTER_NAME=$CLUSTER_NAME SKIP_BUILD=true SKIP_LOAD=true PGBOUNCER_POOL=100 ./deploy/deploy.sh
kubectl -n benchmark-env set env deployment/holistic-orchestrator ORCH_MODE=passthrough
kubectl -n benchmark-env rollout status deployment/holistic-orchestrator
HOST_IP=$HOST_IP REPEATS=10 \
  RESULTS_ROOT=../results/custom-runs/pilot-pool-100 \
  ./pilot-closed-loop/run-order-spectrum-test.sh

# 1C. Orchestrator mode paralel
kubectl -n benchmark-env set env deployment/holistic-orchestrator ORCH_MODE=parallel TIER3_MODE=restart
kubectl -n benchmark-env rollout status deployment/holistic-orchestrator
HOST_IP=$HOST_IP REPEATS=10 \
  RESULTS_ROOT=../results/custom-runs/pilot-parallel-orchestrator \
  ./pilot-closed-loop/run-order-spectrum-test.sh
```

> [!WARNING]
> **Catatan Transparansi Generator (`loadgen/loadgen.py`):**
> Data arsip Studi 1 pada [`results/01-pilot-closed-loop/`](./results/01-pilot-closed-loop/) direkam menggunakan generator *closed-loop* awal sebelum peningkatan metodologi. Di repositori ini, `src/loadgen/loadgen.py` sudah memakai **generator *open-loop* deterministik (`aiohttp`)** bebas *coordinated omission*, sehingga eksekusi ulang `run-order-spectrum-test.sh` akan menghasilkan *offered load* seragam dan latensi `2xx` terpisah dari `429`/`5xx`.

### Studi 2 — Matriks *Open-Loop* Utama & Ablasi (`02-main-openloop-matrix/`, 80 Run — Section V–VI Paper)
Tahap evaluasi konfirmatori dengan reset penuh antar-run (`openloop-matrix/reset-state.sh` dengan urutan yang telah diperbaiki agar bebas *post-P0 reset race*), pengacakan urutan konfigurasi (*seeded shuffle*), 8 konfigurasi (`B0, B1, P0, P1, A1–A4`), dan 2 skenario (`openloop-order-standard-acid`, `openloop-order-async-queue`):
```bash
cd experiments/src

# 1. Deploy dengan PgBouncer pool awal = 25
HOST_IP=$HOST_IP CLUSTER_NAME=$CLUSTER_NAME SKIP_BUILD=true SKIP_LOAD=true PGBOUNCER_POOL=25 ./deploy/deploy.sh

# 2. Smoke test wajib (2 run, ±10 menit)
HOST_IP=$HOST_IP REPS=1 \
  SCENARIOS="openloop-order-standard-acid" \
  CONFIGS="B0-static P1-orch-tiered" \
  MATRIX_ID=smoke \
  ./openloop-matrix/run-matrix.sh

# 3. Matriks penuh 80 run (≈7 jam, mendukung resume otomatis)
HOST_IP=$HOST_IP REPS=5 MATRIX_ID=matrix-$(date +%Y%m%d) \
  ./openloop-matrix/run-matrix.sh
```
Baca protokol rinci di [`src/OPENLOOP_PROTOCOL.md`](./src/OPENLOOP_PROTOCOL.md).

---

## 3. Reproduksi Tabel, Uji Statistik, 5 Grafik Paper & Notebook Tanpa Cluster

```bash
# 1. Regenerasi runs.csv, summary.csv/md, tests.csv (P1 vs B0,B1,P0,A1-A4), & table_results.tex
python3 experiments/src/openloop-matrix/analyze.py \
  experiments/results/02-main-openloop-matrix \
  --slo-ms 1000 --include-all --out-dir /tmp/audit-openloop

# 2. Regenerasi 5 grafik PDF paper (Fig. 2-6) & cetak korelasi Spearman tie-adjusted
python3 experiments/src/openloop-matrix/make_figures.py \
  experiments/results/02-main-openloop-matrix \
  /tmp/audit-openloop/runs.csv \
  /tmp/audit-openloop/figures

# 3. Buka 7 Jupyter Notebook interaktif
cd experiments/notebooks && jupyter notebook
```

Lihat detail lengkap di [results/README.md](./results/README.md) dan [notebooks/README.md](./notebooks/README.md).
