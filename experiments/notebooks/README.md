# Analisis Jupyter Notebook per Studi Eksperimen (`experiments/notebooks/`)

Direktori ini berisi 7 paket Jupyter Notebook yang berpasangan dengan dataset di [`../results/`](../results/), beserta laporan sintesis 170 run:

* **Laporan Sintesis 170 Run:** [`analisa-final.md`](./analisa-final.md)

---

## Peta Pengelompokan Notebook

| Studi (Bagian Paper) | Direktori Notebook | Dataset Sumber (`../results/`) | Fokus Analisis |
|---|---|---|---|
| Studi 1A — Pilot (Section IV-D) | [`01-pilot-closed-loop/baseline-pool-25/`](./01-pilot-closed-loop/baseline-pool-25/) | `../results/01-pilot-closed-loop/baseline-pool-25/` & `baseline-pool-100/` | Pilot baseline `default_pool_size=25` dan uji Mann-Whitney U untuk Two-Stage Bottleneck Migration (`pool 25 -> 100`, $p=0,0002$) |
| Studi 1B — Pilot (Section IV-D) | [`01-pilot-closed-loop/baseline-pool-100/`](./01-pilot-closed-loop/baseline-pool-100/) | `../results/01-pilot-closed-loop/baseline-pool-100/` | Low CPU–High Latency, row-lock PostgreSQL, consumer lag Redis, dan collision `HTTP 409` |
| Studi 1C — Pilot (Section IV-D) | [`01-pilot-closed-loop/parallel-orchestrator/`](./01-pilot-closed-loop/parallel-orchestrator/) | `../results/01-pilot-closed-loop/parallel-orchestrator/` vs `baseline-pool-100/` | Evaluasi pilot orchestrator paralel dan 3 bias metodologi closed-loop |
| Studi 2A — Main ACID (Section VI) | [`02-main-openloop-matrix/acid-baselines-vs-proposed/`](./02-main-openloop-matrix/acid-baselines-vs-proposed/) | `../results/02-main-openloop-matrix/openloop-order-standard-acid/` | Perbandingan `P1-orch-tiered` vs `B0-static`, `B1-hpa-cpu`, `P0-orch-legacy` pada ACID + `pg_stat_statements` |
| Studi 2A — Main ACID Ablasi | [`02-main-openloop-matrix/acid-ablation/`](./02-main-openloop-matrix/acid-ablation/) | `../results/02-main-openloop-matrix/openloop-order-standard-acid/` | Kontribusi tiap tier (`P1` vs `A1–A4`) dan analisis premature shedding release lewat `decisions.jsonl` |
| Studi 2B — Main Async (Section VI) | [`02-main-openloop-matrix/async-baselines-vs-proposed/`](./02-main-openloop-matrix/async-baselines-vs-proposed/) | `../results/02-main-openloop-matrix/openloop-order-async-queue/` | Perbandingan `P1` vs `B0`, `B1`, `P0` pada Async Redis Streams dan efek `FOR UPDATE` 8,7× |
| Studi 2B — Main Async Ablasi | [`02-main-openloop-matrix/async-ablation/`](./02-main-openloop-matrix/async-ablation/) | `../results/02-main-openloop-matrix/openloop-order-async-queue/` | Kontribusi tiap tier pada jalur producer-consumer asinkron |

---

## Cara Menjalankan Ulang Notebook

Sel setup di ketujuh notebook otomatis mendeteksi root `experiments/` beserta `results/` dan `notebooks/`.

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
Atur variabel lingkungan `OPENLOOP_MATRIX_DIR` tanpa mengubah isi notebook:
```bash
OPENLOOP_MATRIX_DIR=/path/ke/results/openloop-matrix-runs/matrix-YYYYMMDD \
  jupyter nbconvert --to notebook --execute --inplace \
  experiments/notebooks/02-main-openloop-matrix/acid-baselines-vs-proposed/analisa-openloop-acid-baselines-vs-proposed.ipynb
```
