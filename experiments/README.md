# Direktori Eksperimen, Dataset Aktual & Notebook Analisis (`experiments/`)

Direktori ini membagi seluruh file pengujian ke dalam 3 subdirektori yang mengikuti dua studi pada paper (`Section IV-D` dan `Section V–VI`):

| Direktori | Peran | Isi Utama |
|---|---|---|
| [`src/`](./src/) | Kode reproduksi, harness, dan pembuat tabel/grafik paper | Dibagi per fungsi: [`deploy/`](./src/deploy/), [`loadgen/`](./src/loadgen/), [`collectors/`](./src/collectors/), [`pilot-closed-loop/`](./src/pilot-closed-loop/), [`scenarios/`](./src/scenarios/), [`config/`](./src/config/), dan skrip utama [`openloop-matrix/`](./src/openloop-matrix/) (`run-matrix.sh`, `reset-state.sh`, `analyze.py`, `make_figures.py`). |
| [`results/`](./results/) | Dataset hasil pengujian (170 run) | Data mentah dan telemetri Prometheus (~815 MB), dibagi sesuai dua studi paper: [`01-pilot-closed-loop/`](./results/01-pilot-closed-loop/) (90 run) dan [`02-main-openloop-matrix/`](./results/02-main-openloop-matrix/) (80 run). |
| [`notebooks/`](./notebooks/) | Jupyter Notebook analisis per studi | 7 paket Jupyter Notebook yang berpasangan dengan `results/`, 79 grafik PNG 150 DPI, 28 CSV ringkasan, dan laporan sintesis [analisa-final.md](./notebooks/analisa-final.md). |

---

## 1. Konfigurasi Awal Lingkungan (`src/config/`)

Ubah variabel lingkungan lewat [`src/config/environment.env`](./src/config/environment.env) atau langsung di CLI:
```bash
cd experiments/src
export HOST_IP=<IP_HOST_CLUSTER_ANDA>      # misal: 127.0.0.1 atau 192.168.1.50
export CLUSTER_NAME=<NAMA_CLUSTER_ANDA>    # misal: benchmark-cluster
```
Urutan prioritas konfigurasi: CLI $>$ `scenario.env` $>$ `config/experiment.env` / `config/environment.env` $>$ default (`127.0.0.1`).

---

## 2. Panduan Reproduksi Studi 1 & Studi 2

### Studi 1 — Pilot *Closed-Loop* Bereplikasi (`01-pilot-closed-loop/`, 90 Run — Section IV-D Paper)
Membandingkan `pool=25` vs `pool=100` (two-stage bottleneck migration) dan orchestrator mode paralel pada 3 skenario order (`order-sync-lock`, `order-standard-acid`, `order-async-queue`):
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
> **Catatan soal `loadgen/loadgen.py`:**
> Data arsip Studi 1 di [`results/01-pilot-closed-loop/`](./results/01-pilot-closed-loop/) direkam memakai generator closed-loop lama. Versi `src/loadgen/loadgen.py` di repositori ini sudah memakai generator open-loop (`aiohttp`) yang bebas coordinated omission. Jika `run-order-spectrum-test.sh` dijalankan ulang, beban kirim akan seragam dan latensi `2xx` dipisah dari `429`/`5xx`.

### Studi 2 — Matriks *Open-Loop* Utama & Ablasi (`02-main-openloop-matrix/`, 80 Run — Section V–VI Paper)
Evaluasi utama dengan reset penuh sebelum tiap run (`openloop-matrix/reset-state.sh` dengan urutan reset yang memperbaiki post-P0 reset race), urutan konfigurasi acak (seeded shuffle), 8 konfigurasi (`B0, B1, P0, P1, A1–A4`), dan 2 skenario (`openloop-order-standard-acid`, `openloop-order-async-queue`):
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
Protokol lengkap ada di [`src/OPENLOOP_PROTOCOL.md`](./src/OPENLOOP_PROTOCOL.md).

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

Detail lain ada di [results/README.md](./results/README.md) dan [notebooks/README.md](./notebooks/README.md).
