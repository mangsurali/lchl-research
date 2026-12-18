# Laporan Analisa Final — Baseline (Tanpa Orchestrator, N=10 Repetisi)

> Sumber data: `experiments/results/01-pilot-closed-loop/baseline-pool-100/` (30 run: 3 skenario × 10 repetisi, generator closed-loop v2 dari klien remote, 2 pod `app-backend`, 2 pod `app-worker`, PgBouncer `default_pool_size=100`).

## 1. Ringkasan Kuantitatif (Mean ± SD, N=10)

| Skenario                    |   N | Sent (mean ± SD)   | Success %     | Conflict 409 %   | p50 (ms)      | p95 (ms)      | p99 (ms)        | p99/p50   |   CPU BE Mean (mc) |   PG Lock Max |   PGB Wait Max |
|:----------------------------|----:|:-------------------|:--------------|:-----------------|:--------------|:--------------|:----------------|:----------|-------------------:|--------------:|---------------:|
| Async-Order (/orders/async) |  10 | 40240 ± 9991       | 99.0% ± 1.7%  | 0.0%             | 115.7 ± 24.1  | 540.6 ± 379.4 | 1137.1 ± 1072.1 | 12.8x     |              104.1 |           0.9 |              0 |
| ACID-Order  (/orders)       |  10 | 12374 ± 79         | 100.0% ± 0.0% | 0.0%             | 1679.7 ± 29.2 | 2786.2 ± 68.1 | 3333.8 ± 220.1  | 2.0x      |               75   |          49   |              0 |
| Sync-Order  (/orders/sync)  |  10 | 55359 ± 1127       | 5.6% ± 0.3%   | 94.4%            | 178.1 ± 13.5  | 323.5 ± 21.3  | 474.0 ± 131.1   | 2.7x      |              120.6 |           0   |              0 |

## 2. Diagnosis Root Cause per Skenario

1. **ACID-Order (`/api/v1/orders`):**
   - **Penyebab utama:** Antrean row-level lock PostgreSQL di Hot SKU (`pg_lock_waiting_sessions` mencapai ~49 sesi) dengan `pgbouncer_clients_waiting = 0` karena pool sudah dinaikkan ke 100.
   - **CPU rendah meski latensi tinggi:** Rata-rata CPU `app-backend` hanya ~78 mc (<16% dari limit 500m), sehingga HPA berbasis CPU tidak bereaksi walau `p95` mencapai 2.786 ms.
   - **Bias closed-loop:** Karena server melambat, generator hanya bisa mengirim ~12.374 request, jauh di bawah target ~55k.
2. **Async-Order (`/api/v1/orders/async`):**
   - **Penyebab utama:** Antrean di edge/TCP (Client p95 `540,6 ms` vs In-Mesh `~72,5 ms`) dan penumpukan backlog Redis Stream (>143.000 pesan) pada 2 pod `app-worker` statis, sehingga sebaran tail latency sangat lebar (`p99 = 1.137 ± 1.072 ms`).
3. **Sync-Order (`/api/v1/orders/sync`):**
   - **Penyebab utama:** Tabrakan lock di Hot SKU 1 membuat 94,4% transaksi ditolak (`HTTP 409 Conflict`) dan hanya 5,6% yang berhasil.
