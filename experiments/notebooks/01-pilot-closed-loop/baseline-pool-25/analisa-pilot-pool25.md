# Laporan Analisa Final — Baseline-0 (PgBouncer `default_pool_size = 25`, N=10 Repetisi)

> Sumber data: `experiments/results/01-pilot-closed-loop/baseline-pool-25/` (30 run: 3 skenario × 10 repetisi, generator *closed-loop* v2 dari klien remote, 2 pod `app-backend`, 2 pod `app-worker`, **PgBouncer `default_pool_size = 25`**).

## 1. Ringkasan Kuantitatif `baseline-0` (Mean ± SD, N=10)

| Skenario                    |   N | Sent (mean ± SD)   | Success %     | Conflict 409 %   |   Failed (Timeout/Err) | p50 (ms)       | p95 (ms)       | p99 (ms)       |   CPU BE Mean (mc) |   PGB Wait Max |   PGB Wait Avg Max (ms) |   PG Lock Max |
|:----------------------------|----:|:-------------------|:--------------|:-----------------|-----------------------:|:---------------|:---------------|:---------------|-------------------:|---------------:|------------------------:|--------------:|
| Async-Order (/orders/async) |  10 | 46664 ± 3839       | 100.0% ± 0.0% | 0.0%             |                      0 | 254.8 ± 42.2   | 518.0 ± 93.4   | 682.1 ± 127.7  |              148.3 |            0   |                       0 |             1 |
| ACID-Order  (/orders)       |  10 | 7996 ± 173         | 98.8% ± 2.3%  | 0.0%             |                     95 | 2333.6 ± 156.0 | 4164.7 ± 190.1 | 4683.1 ± 367.5 |               95.7 |           44.2 |                   25943 |            24 |
| Sync-Order  (/orders/sync)  |  10 | 52490 ± 3724       | 2.5% ± 0.5%   | 97.5%            |                      0 | 173.6 ± 18.0   | 362.1 ± 25.9   | 490.9 ± 43.1   |              145.1 |            0   |                       0 |             0 |

## 2. Bukti Empiris Migrasi Bottleneck: `baseline-0` (`pool=25`) vs `baseline` (`pool=100`)

| Skenario    | Sent (p25 -> p100)      | p50 (p25 -> p100)                      | p95 (p25 -> p100)                      | PGB Wait Max (p25 -> p100)   | PG Lock Max (p25 -> p100)   |
|:------------|:------------------------|:---------------------------------------|:---------------------------------------|:-----------------------------|:----------------------------|
| async-order | 46664 -> 40240 (-13.8%) | 254.8 -> 115.7 ms (-54.6%, p=0.0002)   | 518.0 -> 540.6 ms (+4.4%, p=0.0452)    | 0.0 -> 0.0                   | 1.0 -> 0.9                  |
| acid-order  | 7996 -> 12374 (+54.8%)  | 2333.6 -> 1679.7 ms (-28.0%, p=0.0002) | 4164.7 -> 2786.2 ms (-33.1%, p=0.0002) | 44.2 -> 0.0                  | 24.0 -> 49.0                |
| sync-order  | 52490 -> 55359 (+5.5%)  | 173.6 -> 178.1 ms (+2.6%, p=0.5966)    | 362.1 -> 323.5 ms (-10.7%, p=0.0046)   | 0.0 -> 0.0                   | 0.0 -> 0.0                  |

## 3. Diagnosis Root Cause & Makna Ilmiah

1. **ACID-Order — Bottleneck Ganda (PgBouncer Pool Exhaustion + PostgreSQL Row-Lock):**
   - Dengan `pool_size = 25`, PgBouncer langsung jenuh pada fase spike dengan rata-rata puncak **44,2 klien menunggu** dan **`avg_wait_time` menembus 25,9 detik**, sementara `pg_lock_waiting_sessions` terkunci pada plafon **24 sesi** (`pool_size - 1`).
   - Dampaknya: `p50 = 2.333,6 ms`, **`p95 = 4.164,7 ms`**, `p99 = 4.683,1 ms`, `95` request gagal/timeout, dan throughput injeksi tertahan di hanya **7.996 req** — padahal CPU `app-backend` hanya **95,7 mc** (<20% limit 500m).
   - **Perbandingan terhadap `baseline` (`pool_size = 100`):** Memperbesar pool dari 25 ke 100 secara statistik signifikan ($p = 0.0002$) menurunkan `p95` sebesar **-33,1%** (`4.164,7 → 2.786,2 ms`), menaikkan *sent* **+54,8%** (`7.996 → 12.374`), dan **mengeliminasi antrean PgBouncer (`44,2 → 0`)**. **Namun bottleneck segera berpindah (*migrated*) ke lapisan berikutnya: `pg_lock_waiting_sessions` melonjak 2× lipat (`24 → 49` sesi)** sehingga `p95` tetap jauh di atas SLO (`2.786 ms`). Ini memvalidasi secara empiris mengapa **Tier 2 (PgBouncer tuning)** bermanfaat besar namun **tetap membutuhkan Tier 4 (Admission Control)**.
2. **Async-Order:**
   - Sukses **100%** (`46.664 ± 3.839` req), `p50 = 254,8 ms`, `p95 = 518,0 ± 93,4 ms`, `pgb_wait = 0`, tetapi **`redis_stream_backlog_length` menumpuk hingga 310.069 pesan** pada 2 pod `app-worker`.
3. **Sync-Order:**
   - Mengalami *collision collapse* lebih parah: **97,5% ditolak (`51.172` HTTP 409 Conflict)**, hanya **2,5%** (`1.318` order) yang berhasil.
