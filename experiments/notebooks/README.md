# Analisis Jupyter Notebook per Studi Eksperimen (`experiments/notebooks/`)

Direktori ini menyimpan **7 paket Jupyter Notebook independen** yang dikelompokkan sejajar **1-ke-1** dengan dataset pada [`../results/`](../results/), beserta laporan sintesis menyeluruh yang sinkron dengan draft paper:

* **Laporan Sintesis Lengkap (170 Run, Sinkron Paper):** [`analisa-final.md`](./analisa-final.md)

---

## Peta Pengelompokan Notebook

| Studi (Bagian Paper) | Direktori Notebook | Dataset Sumber (`../results/`) | Fokus Analisis |
|---|---|---|---|
| **Studi 1A — Pilot (Section IV-D)** | [`01-pilot-closed-loop/baseline-pool-25/`](./01-pilot-closed-loop/baseline-pool-25/) | `../results/01-pilot-closed-loop/baseline-pool-25/` & `baseline-pool-100/` | Pilot baseline `default_pool_size=25` & uji Mann-Whitney U ***Two-Stage Bottleneck Migration*** (`pool 25 -> 100`, $p=0,0002$) |
| **Studi 1B — Pilot (Section IV-D)** | [`01-pilot-closed-loop/baseline-pool-100/`](./01-pilot-closed-loop/baseline-pool-100/) | `../results/01-pilot-closed-loop/baseline-pool-100/` | *Low CPU – High Latency Paradox*, saturasi row-lock PostgreSQL, consumer lag Redis, & collision collapse `HTTP 409` |
| **Studi 1C — Pilot (Section IV-D)** | [`01-pilot-closed-loop/parallel-orchestrator/`](./01-pilot-closed-loop/parallel-orchestrator/) | `../results/01-pilot-closed-loop/parallel-orchestrator/` vs `baseline-pool-100/` | Evaluasi pilot orchestrator paralel & audit 3 bias metodologis *closed-loop* |
| **Studi 2A — Main ACID (Section VI)** | [`02-main-openloop-matrix/acid-baselines-vs-proposed/`](./02-main-openloop-matrix/acid-baselines-vs-proposed/) | `../results/02-main-openloop-matrix/openloop-order-standard-acid/` | Komparasi `P1-orch-tiered` vs `B0-static`, `B1-hpa-cpu`, `P0-orch-legacy` pada ACID + `pg_stat_statements` |
| **Studi 2A — Main ACID Ablasi** | [`02-main-openloop-matrix/acid-ablation/`](./02-main-openloop-matrix/acid-ablation/) | `../results/02-main-openloop-matrix/openloop-order-standard-acid/` | Isolasi kontribusi Tier 1–4 (`P1` vs `A1–A4`) & investigasi *premature shedding release* lewat `decisions.jsonl` |
| **Studi 2B — Main Async (Section VI)** | [`02-main-openloop-matrix/async-baselines-vs-proposed/`](./02-main-openloop-matrix/async-baselines-vs-proposed/) | `../results/02-main-openloop-matrix/openloop-order-async-queue/` | Komparasi `P1` vs `B0`, `B1`, `P0` pada Async Redis Streams + rantai kausal `FOR UPDATE` 8,7× |
| **Studi 2B — Main Async Ablasi** | [`02-main-openloop-matrix/async-ablation/`](./02-main-openloop-matrix/async-ablation/) | `../results/02-main-openloop-matrix/openloop-order-async-queue/` | Isolasi kontribusi Tier 1–4 pada jalur *decoupled producer-consumer* |

---

## Cara Menjalankan Ulang Notebook

Seluruh sel setup pada ke-7 notebook sudah **terparameterisasi otomatis** (mendeteksi root `experiments/` dengan `results/` dan `notebooks/`).

### 1. Instal Dependensi Python Analisis
```bash
pip install -r ../src/requirements-analysis.txt
```

### 2. Menjalankan Secara Interaktif (Jupyter)
```bash
cd experiments/notebooks
jupyter notebook
```

### 3. Menjalankan Headless terhadap Dataset Arsip (`../results/`)
```bash
jupyter nbconvert --to notebook --execute --inplace \
  experiments/notebooks/02-main-openloop-matrix/acid-baselines-vs-proposed/analisa-openloop-acid-baselines-vs-proposed.ipynb
```

### 4. Menjalankan terhadap Dataset Baru Hasil Reproduksi Anda
Gunakan variabel lingkungan `OPENLOOP_MATRIX_DIR` tanpa mengubah kode notebook:
```bash
OPENLOOP_MATRIX_DIR=/path/ke/results/openloop-matrix-runs/matrix-YYYYMMDD \
  jupyter nbconvert --to notebook --execute --inplace \
  experiments/notebooks/02-main-openloop-matrix/acid-baselines-vs-proposed/analisa-openloop-acid-baselines-vs-proposed.ipynb
```
