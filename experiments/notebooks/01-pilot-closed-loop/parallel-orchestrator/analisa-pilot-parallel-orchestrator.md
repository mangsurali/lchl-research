# Laporan Analisa Final — Close-Loop + Holistic Orchestrator (N=10 Repetisi)

> Sumber data: `experiments/results/01-pilot-closed-loop/parallel-orchestrator/` (30 run: 3 skenario × 10 repetisi, generator *closed-loop* v2) dibandingkan terhadap `results/01-pilot-closed-loop/baseline-pool-100/` (30 run).

## 1. Perbandingan Statistik vs Baseline (Mean ± SD, Mann-Whitney U)

| Skenario    |   Base Sent |   Orch Sent | Orch Succ %   | Orch Shed/429 %   | Base p50 (ms)   | Orch p50 (ms)   | p50 Δ%             | Base p95 (ms)   | Orch p95 (ms)   | p95 Δ%            | BE / WK Max   | Orch CPU Max   |
|:------------|------------:|------------:|:--------------|:------------------|:----------------|:----------------|:-------------------|:----------------|:----------------|:------------------|:--------------|:---------------|
| async-order |       40240 |       40711 | 91.6%         | 8.4%              | 115.7 ± 24.1    | 254.8 ± 12.9    | +120.3% (p=0.0002) | 540.6 ± 379.4   | 670.9 ± 70.6    | +24.1% (p=0.0028) | 8 / 8         | 194.6 mc       |
| acid-order  |       12374 |       27047 | 33.3%         | 64.6%             | 1679.7 ± 29.2   | 217.8 ± 125.0   | -87.0% (p=0.0002)  | 2786.2 ± 68.1   | 1624.1 ± 349.6  | -41.7% (p=0.0002) | 8 / 2         | 103.2 mc       |
| sync-order  |       55359 |       53376 | 0.0%          | 0.0%              | 178.1 ± 13.5    | 192.8 ± 26.2    | +8.3% (p=0.0452)   | 323.5 ± 21.3    | 347.1 ± 25.3    | +7.3% (p=0.0452)  | 2 / 2         | 315.2 mc       |

## 2. Temuan Kunci Efektivitas Orchestrator & Keterbatasan Metodologi Closed-Loop

1. **ACID-Order:**
   - **Dampak Terukur:** `app-backend` otomatis scale **2 → 8 pod**; latensi `p50` turun **-87,0%** (`1.679,7 → 217,8 ms`) dan `p95` turun **-41,7%** (`2.786,2 → 1.624,1 ms`).
   - **Efek Samping Scaling pada DB:** Dengan 8 pod backend membombardir PostgreSQL serentak, `pg_lock_waiting_sessions` meningkat hingga **96 sesi** (dari 49 di baseline) dan `pgbouncer_clients_waiting` naik ke **23 klien**.
2. **Async-Order:**
   - `app-backend` scale **2 → 8 pod** dan `app-worker` scale **2 → 4 pod**. Variansi *tail latency* terpangkas drastis (`p95 SD` turun dari `±379,4 ms` di baseline menjadi **`±70,6 ms`**; `p99 SD` turun dari `±1.072,1 ms` menjadi **`±102,4 ms`**) dengan 91,6% sukses.
3. **Anomali Sync-Order (100% HTTP 409 Conflict):**
   - Seluruh 10 run mencatat `0%` sukses (`53.376` HTTP 409) karena tidak adanya *reset state* database/stok dan kunci antar-run pada harness lama (stok Hot SKU 1 sudah habis / lock contention permanen dari rangkaian run sebelumnya).
4. **3 Bias Metodologis Closed-Loop yang Mendorong Protokol Open-Loop Matrix:**
   - **Offered Load Tidak Adil:** `acid-order` baseline hanya menerima `12.374` req, sedangkan `close-loop+orch` menerima `27.047` req (2,19x lebih banyak karena respon cepat 429 membebaskan thread klien).
   - **Pencampuran Latensi 429 dan 2xx:** Penurunan `p50/p95` di `loadgen.py` v2 tercampur oleh 65% respons cepat HTTP 429.
   - **Tanpa Reset State DB & Redis:** `redis_stream_backlog_length` menumpuk hingga >536.000 pesan lintas run dan stok tidak di-reset. Seluruh celah inilah yang diperbaiki tuntas di eksperimen **v3**.
