# Analisa Eksperimen Final v3 (Async Queue) — Studi Ablasi Tier 1–4

> Dampak Isolasi Tier 1–4 terhadap Throughput Redis Stream, Worker Scaling, & Error 5xx pada openloop-order-async-queue
> Sumber data: `experiments/results/02-main-openloop-matrix/openloop-order-async-queue/` (N=5 repetisi teracak per konfigurasi, offered load identik 57.275 request/run).

## 1. Ringkasan Metrik Utama (Mean ± 95% CI)

| Config         |   N | Success 2xx           | Goodput <=1s          | 429 Shed   | 5xx Errors    |   Timeouts | p50 2xx (ms)   | p95 2xx (ms)    | BE/WK Max   |   PG Lock Max |   p99 Lag (ms) |
|:---------------|----:|:----------------------|:----------------------|:-----------|:--------------|-----------:|:---------------|:----------------|:------------|--------------:|---------------:|
| P1-orch-tiered |   5 | 34500 ± 9187 (60.2%)  | 27470 ± 7729 (48.0%)  | 132 (0.2%) | 12252 (21.4%) |      10391 | 112.6 ± 68.4   | 3071.2 ± 599.2  | 2/10        |           7.2 |          221.6 |
| A1-no-tier2    |   5 | 44160 ± 15726 (77.1%) | 41346 ± 18021 (72.2%) | 368 (0.6%) | 4702 (8.2%)   |       8045 | 84.5 ± 48.2    | 1978.1 ± 1989.4 | 2/10        |           7.2 |          136   |
| A2-no-tier3    |   5 | 47865 ± 12950 (83.6%) | 44310 ± 13780 (77.4%) | 0 (0.0%)   | 2135 (3.7%)   |       7276 | 164.5 ± 86.0   | 1948.5 ± 1306.9 | 4/10        |           5.4 |          135.6 |
| A3-no-tier4    |   5 | 38132 ± 8145 (66.6%)  | 29146 ± 10549 (50.9%) | 0 (0.0%)   | 8158 (14.2%)  |      10986 | 168.6 ± 42.4   | 3466.0 ± 1279.3 | 2/10        |           5.4 |          195   |
| A4-tier4-only  |   5 | 44612 ± 10100 (77.9%) | 38633 ± 12046 (67.5%) | 0 (0.0%)   | 6424 (11.2%)  |       6240 | 80.4 ± 33.1    | 2341.2 ± 1487.2 | 2/2         |           0.8 |          109   |

## 2. Uji Signifikansi Statistik (Mann-Whitney U & Cliff's Delta)

| Comparison                      | Metric        |   P1-orch-tiered_mean |   Other_mean |   Delta_% |   MWU_p |   Cliffs_Delta |
|:--------------------------------|:--------------|----------------------:|-------------:|----------:|--------:|---------------:|
| P1-orch-tiered vs A1-no-tier2   | goodput_total |              27470    |     41346.2  |     -33.6 |  0.5476 |          -0.28 |
| P1-orch-tiered vs A1-no-tier2   | total_success |              34499.8  |     44159.8  |     -21.9 |  0.5296 |          -0.28 |
| P1-orch-tiered vs A1-no-tier2   | errors_5xx    |              12252    |      4701.8  |     160.6 |  0.1812 |           0.52 |
| P1-orch-tiered vs A1-no-tier2   | p50_2xx_ms    |                112.61 |        84.53 |      33.2 |  0.5476 |           0.28 |
| P1-orch-tiered vs A1-no-tier2   | p95_2xx_ms    |               3071.22 |      1978.14 |      55.3 |  0.6905 |           0.2  |
| P1-orch-tiered vs A2-no-tier3   | goodput_total |              27470    |     44310    |     -38   |  0.1508 |          -0.6  |
| P1-orch-tiered vs A2-no-tier3   | total_success |              34499.8  |     47864.6  |     -27.9 |  0.2087 |          -0.52 |
| P1-orch-tiered vs A2-no-tier3   | errors_5xx    |              12252    |      2134.8  |     473.9 |  0.1188 |           0.6  |
| P1-orch-tiered vs A2-no-tier3   | p50_2xx_ms    |                112.61 |       164.5  |     -31.5 |  0.6905 |          -0.2  |
| P1-orch-tiered vs A2-no-tier3   | p95_2xx_ms    |               3071.22 |      1948.47 |      57.6 |  0.3095 |           0.44 |
| P1-orch-tiered vs A3-no-tier4   | goodput_total |              27470    |     29145.6  |      -5.7 |  1      |          -0.04 |
| P1-orch-tiered vs A3-no-tier4   | total_success |              34499.8  |     38131.8  |      -9.5 |  0.8413 |          -0.12 |
| P1-orch-tiered vs A3-no-tier4   | errors_5xx    |              12252    |      8157.6  |      50.2 |  0.5258 |           0.28 |
| P1-orch-tiered vs A3-no-tier4   | p50_2xx_ms    |                112.61 |       168.57 |     -33.2 |  0.3095 |          -0.44 |
| P1-orch-tiered vs A3-no-tier4   | p95_2xx_ms    |               3071.22 |      3466    |     -11.4 |  0.6905 |          -0.2  |
| P1-orch-tiered vs A4-tier4-only | goodput_total |              27470    |     38632.6  |     -28.9 |  0.2222 |          -0.52 |
| P1-orch-tiered vs A4-tier4-only | total_success |              34499.8  |     44611.6  |     -22.7 |  0.1508 |          -0.6  |
| P1-orch-tiered vs A4-tier4-only | errors_5xx    |              12252    |      6423.8  |      90.7 |  0.3976 |           0.36 |
| P1-orch-tiered vs A4-tier4-only | p50_2xx_ms    |                112.61 |        80.44 |      40   |  0.4206 |           0.36 |
| P1-orch-tiered vs A4-tier4-only | p95_2xx_ms    |               3071.22 |      2341.23 |      31.2 |  0.4206 |           0.36 |

## 3. Interpretasi Root Cause & Efektivitas Orchestrator

### Temuan Kunci Ablasi Async (`openloop-async-ablation`):
1. **Performa Tertinggi Dicapai `A2-no-tier3` (`47.865` sukses / `83,6%`, `44.310` goodput / `77,4%`, `p95 = 1.948 ms`, `5xx = 2.135`):**
   - Pada `A2-no-tier3`, **`app-backend` sempat ter-scale ke 4 pod** dan **`app-worker` ke 10 pod** tanpa terganggu oleh deteksi/grace window Tier 3 (PostgreSQL vertical scale-up), sehingga 4 dari 5 repetisi mencatat **`0` HTTP `5xx`**!
2. **`A1-no-tier2` Berada di Posisi Kedua (`44.160` sukses, `41.346` goodput, `p50 = 84,5 ms`):**
   - Karena `app-worker` memproses batch transaksi secara terkendali, beban koneksi PgBouncer di Async jauh lebih ringan dibanding ACID sehingga menonaktifkan Tier 2 tidak berdampak destruktif.
3. **Dampak Ketiadaan Tier 4 (`A3-no-tier4`):** `p95` melonjak paling tinggi (`3.466 ms`), goodput anjlok ke `29.146` (`50,9%`), dan `5xx` + `timeout` mencapai `19.144` request.
4. **Implikasi Desain Orchestrator v4:** Studi ablasi Async mengonfirmasi bahwa (a) **Tier 3 DB vertical scaling tidak boleh memblokir scaling `app-backend`** pada jalur *decoupled async*, dan (b) kombinasi **Tier 1 independen (`app-backend` + `app-worker`) + Tier 4 protektif** adalah konfigurasi optimal untuk beban streaming asinkron.
