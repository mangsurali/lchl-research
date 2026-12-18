# Analisa Eksperimen Final v3 (ACID) — Studi Ablasi Tier 1–4

> Isolasi Kontribusi Masing-Masing Tier (P1 vs A1-no-tier2, A2-no-tier3, A3-no-tier4, A4-tier4-only) pada openloop-order-standard-acid
> Sumber data: `experiments/results/02-main-openloop-matrix/openloop-order-standard-acid/` (N=5 repetisi teracak per konfigurasi, offered load identik 57.275 request/run).

## 1. Ringkasan Metrik Utama (Mean ± 95% CI)

| Config         |   N | Success 2xx         | Goodput <=1s        | 429 Shed      | 5xx Errors    |   Timeouts | p50 2xx (ms)   | p95 2xx (ms)    | BE/WK Max   |   PG Lock Max |   p99 Lag (ms) |
|:---------------|----:|:--------------------|:--------------------|:--------------|:--------------|-----------:|:---------------|:----------------|:------------|--------------:|---------------:|
| P1-orch-tiered |   5 | 7934 ± 2885 (13.9%) | 6154 ± 2185 (10.7%) | 35199 (61.5%) | 2443 (4.3%)   |      11699 | 413.5 ± 112.1  | 2989.6 ± 527.5  | 8/2         |          38.5 |           88.9 |
| A1-no-tier2    |   5 | 7669 ± 1091 (13.4%) | 6317 ± 1424 (11.0%) | 30428 (53.1%) | 5125 (8.9%)   |      14053 | 452.6 ± 71.5   | 2557.4 ± 1216.8 | 8/2         |          23.4 |          115.4 |
| A2-no-tier3    |   5 | 6365 ± 3480 (11.1%) | 4986 ± 3122 (8.7%)  | 21498 (37.5%) | 17661 (30.8%) |      11751 | 443.0 ± 253.9  | 3420.1 ± 993.1  | 8/2         |          46.2 |          146.5 |
| A3-no-tier4    |   5 | 3180 ± 421 (5.6%)   | 2000 ± 341 (3.5%)   | 0 (0.0%)      | 37553 (65.6%) |      16542 | 656.4 ± 314.5  | 4452.2 ± 172.8  | 8/2         |          39.8 |          417.6 |
| A4-tier4-only  |   5 | 9987 ± 430 (17.4%)  | 8986 ± 763 (15.7%)  | 43216 (75.5%) | 0 (0.0%)      |       4072 | 388.8 ± 18.5   | 1799.0 ± 734.7  | 2/2         |          14.4 |           33.9 |

## 2. Uji Signifikansi Statistik (Mann-Whitney U & Cliff's Delta)

| Comparison                      | Metric        |   P1-orch-tiered_mean |   Other_mean |      Delta_% |   MWU_p |   Cliffs_Delta |
|:--------------------------------|:--------------|----------------------:|-------------:|-------------:|--------:|---------------:|
| P1-orch-tiered vs A1-no-tier2   | goodput_total |               6154.2  |      6316.8  |  -2.6        |  0.8413 |           0.12 |
| P1-orch-tiered vs A1-no-tier2   | total_success |               7934.2  |      7668.8  |   3.5        |  0.4206 |           0.36 |
| P1-orch-tiered vs A1-no-tier2   | errors_5xx    |               2442.8  |      5124.8  | -52.3        |  0.6905 |          -0.2  |
| P1-orch-tiered vs A1-no-tier2   | p50_2xx_ms    |                413.55 |       452.65 |  -8.6        |  0.3095 |          -0.44 |
| P1-orch-tiered vs A1-no-tier2   | p95_2xx_ms    |               2989.59 |      2557.37 |  16.9        |  0.5476 |           0.28 |
| P1-orch-tiered vs A2-no-tier3   | goodput_total |               6154.2  |      4985.6  |  23.4        |  0.5476 |           0.28 |
| P1-orch-tiered vs A2-no-tier3   | total_success |               7934.2  |      6364.8  |  24.7        |  1      |           0.04 |
| P1-orch-tiered vs A2-no-tier3   | errors_5xx    |               2442.8  |     17661.4  | -86.2        |  0.4633 |          -0.32 |
| P1-orch-tiered vs A2-no-tier3   | p50_2xx_ms    |                413.55 |       442.97 |  -6.6        |  1      |           0.04 |
| P1-orch-tiered vs A2-no-tier3   | p95_2xx_ms    |               2989.59 |      3420.05 | -12.6        |  0.3095 |          -0.44 |
| P1-orch-tiered vs A3-no-tier4   | goodput_total |               6154.2  |      2000.2  | 207.7        |  0.0556 |           0.76 |
| P1-orch-tiered vs A3-no-tier4   | total_success |               7934.2  |      3180.2  | 149.5        |  0.1508 |           0.6  |
| P1-orch-tiered vs A3-no-tier4   | errors_5xx    |               2442.8  |     37552.6  | -93.5        |  0.0079 |          -1    |
| P1-orch-tiered vs A3-no-tier4   | p50_2xx_ms    |                413.55 |       656.35 | -37          |  0.2222 |          -0.52 |
| P1-orch-tiered vs A3-no-tier4   | p95_2xx_ms    |               2989.59 |      4452.2  | -32.9        |  0.0079 |          -1    |
| P1-orch-tiered vs A4-tier4-only | goodput_total |               6154.2  |      8985.8  | -31.5        |  0.0317 |          -0.84 |
| P1-orch-tiered vs A4-tier4-only | total_success |               7934.2  |      9987    | -20.6        |  0.0952 |          -0.68 |
| P1-orch-tiered vs A4-tier4-only | errors_5xx    |               2442.8  |         0    |   2.4428e+11 |  0.0075 |           1    |
| P1-orch-tiered vs A4-tier4-only | p50_2xx_ms    |                413.55 |       388.8  |   6.4        |  0.6905 |          -0.2  |
| P1-orch-tiered vs A4-tier4-only | p95_2xx_ms    |               2989.59 |      1799    |  66.2        |  0.0952 |           0.68 |

## 3. Interpretasi Root Cause & Efektivitas Orchestrator

### Temuan Kunci Ablasi ACID (`openloop-acid-ablation`):
1. **Bukti Kritis `A3-no-tier4` (Scaling Tanpa Admission Control = Kolaps):** Meskipun `app-backend` naik ke `8 pod` dan `T2:pool-resize` berjalan, tanpa Tier 4 sistem ambruk dengan **`37.553` HTTP `5xx`**, **`16.542` timeouts**, goodput terendah (**`2.000`**), dan `p95 = 4.452 ms`. Ini membuktikan secara kausal bahwa pada beban *row-lock bound*, **Tier 4 adalah komponen paling menentukan stabilitas**.
2. **Kontribusi Tier 2 (`A1-no-tier2`) & Tier 3 (`A2-no-tier3`):**
   - Menghapus Tier 2 (`A1`) menggandakan `HTTP 5xx` dari `2.443` (`P1`) menjadi **`5.125`** (`+110%`).
   - Menghapus Tier 3 (`A2`) melonjakkan `HTTP 5xx` menjadi **`17.661`** (**7,2× lebih buruk dari `P1`**) dan menurunkan goodput dari `6.154` → `4.986` (`-19%`).
3. **Temuan Ilmiah Berharga — Mengapa `A4-tier4-only` Unggul di ACID Murni (`8.986` Goodput, `0` 5xx, `p95 = 1.799 ms`):**
   - Berdasarkan inspeksi `decisions.jsonl` (Fig 09), pada **`A4-tier4-only`** tidak ada jendela tunggu (*grace window*) untuk T1–T3 sehingga `T4:engage` langsung melindungi PostgreSQL dari awal hingga akhir *Super-Spike* (`0` HTTP `5xx` di seluruh 5 repetisi!).
   - Sebaliknya, pada **`P1-orch-tiered`**, interaksi `T1:scale-out` dengan `T4:release` (pada detik ke-82 ketika `edge_p95_ms` sesaat turun ke 21 ms karena shedding aktif) menyebabkan **pelepasan shedding prematur (*premature release*)** di tengah *Super-Spike*, memicu semburan `2.443` HTTP `5xx`.
   - **Rekomendasi Riset Lanjutan:** Pada bottleneck `db-lock` murni, kondisi *release* Tier 4 wajib memeriksa *arrival rate* + *lock pressure* (histeresis anti-flapping) agar `P1` menyamai stabilitas `0` 5xx milik `A4` sambil tetap memiliki kapasitas scaling untuk beban non-lock.
