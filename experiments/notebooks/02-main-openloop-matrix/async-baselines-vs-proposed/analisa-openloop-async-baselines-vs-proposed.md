# Analisa Eksperimen Final v3 (Async Queue) — Baselines vs Holistic Orchestrator

> Evaluasi Jalur Asinkron Redis Stream + Worker Consumer (B0, B1, P0, P1) pada openloop-order-async-queue
> Sumber data: `experiments/results/02-main-openloop-matrix/openloop-order-async-queue/` (N=5 repetisi teracak per konfigurasi, offered load identik 57.275 request/run).

## 1. Ringkasan Metrik Utama (Mean ± 95% CI)

| Config         |   N | Success 2xx           | Goodput <=1s          | 429 Shed     | 5xx Errors    |   Timeouts | p50 2xx (ms)   | p95 2xx (ms)    | BE/WK Max   |   PG Lock Max |   p99 Lag (ms) |
|:---------------|----:|:----------------------|:----------------------|:-------------|:--------------|-----------:|:---------------|:----------------|:------------|--------------:|---------------:|
| B0-static      |   5 | 40707 ± 13729 (71.1%) | 38111 ± 15583 (66.5%) | 0 (0.0%)     | 4016 (7.0%)   |      12552 | 103.8 ± 53.5   | 1876.9 ± 1590.2 | 2/2         |           0.8 |          564.8 |
| B1-hpa-cpu     |   5 | 41779 ± 14930 (72.9%) | 37208 ± 15108 (65.0%) | 0 (0.0%)     | 3574 (6.2%)   |      11922 | 85.5 ± 49.3    | 2529.9 ± 1430.7 | 2/2         |           0.8 |          173.1 |
| P0-orch-legacy |   5 | 42083 ± 10666 (73.5%) | 37676 ± 12264 (65.8%) | 7513 (13.1%) | 1099 (1.9%)   |       6579 | 176.2 ± 74.6   | 2479.0 ± 1443.5 | 8/10        |           7.2 |          130   |
| P1-orch-tiered |   5 | 34500 ± 9187 (60.2%)  | 27470 ± 7729 (48.0%)  | 132 (0.2%)   | 12252 (21.4%) |      10391 | 112.6 ± 68.4   | 3071.2 ± 599.2  | 2/10        |           7.2 |          221.6 |

## 2. Uji Signifikansi Statistik (Mann-Whitney U & Cliff's Delta)

| Comparison                       | Metric        |   P1-orch-tiered_mean |   Other_mean |   Delta_% |   MWU_p |   Cliffs_Delta |
|:---------------------------------|:--------------|----------------------:|-------------:|----------:|--------:|---------------:|
| P1-orch-tiered vs B0-static      | goodput_total |              27470    |     38110.6  |     -27.9 |  0.4206 |          -0.36 |
| P1-orch-tiered vs B0-static      | total_success |              34499.8  |     40707.4  |     -15.2 |  0.4206 |          -0.36 |
| P1-orch-tiered vs B0-static      | errors_5xx    |              12252    |      4015.8  |     205.1 |  0.1812 |           0.52 |
| P1-orch-tiered vs B0-static      | p50_2xx_ms    |                112.61 |       103.77 |       8.5 |  0.8413 |           0.12 |
| P1-orch-tiered vs B0-static      | p95_2xx_ms    |               3071.22 |      1876.89 |      63.6 |  0.6905 |           0.2  |
| P1-orch-tiered vs B1-hpa-cpu     | goodput_total |              27470    |     37207.6  |     -26.2 |  0.5476 |          -0.28 |
| P1-orch-tiered vs B1-hpa-cpu     | total_success |              34499.8  |     41779.4  |     -17.4 |  0.6905 |          -0.2  |
| P1-orch-tiered vs B1-hpa-cpu     | errors_5xx    |              12252    |      3574    |     242.8 |  0.2045 |           0.52 |
| P1-orch-tiered vs B1-hpa-cpu     | p50_2xx_ms    |                112.61 |        85.48 |      31.7 |  0.5476 |           0.28 |
| P1-orch-tiered vs B1-hpa-cpu     | p95_2xx_ms    |               3071.22 |      2529.92 |      21.4 |  0.6905 |           0.2  |
| P1-orch-tiered vs P0-orch-legacy | goodput_total |              27470    |     37676    |     -27.1 |  0.2222 |          -0.52 |
| P1-orch-tiered vs P0-orch-legacy | total_success |              34499.8  |     42083.4  |     -18   |  0.3095 |          -0.44 |
| P1-orch-tiered vs P0-orch-legacy | errors_5xx    |              12252    |      1099    |    1014.8 |  0.0907 |           0.68 |
| P1-orch-tiered vs P0-orch-legacy | p50_2xx_ms    |                112.61 |       176.17 |     -36.1 |  0.3095 |          -0.44 |
| P1-orch-tiered vs P0-orch-legacy | p95_2xx_ms    |               3071.22 |      2479.01 |      23.9 |  0.5476 |           0.28 |

## 3. Interpretasi Root Cause & Efektivitas Orchestrator

### Temuan Kunci (`openloop-async-baselines-vs-proposed`):
1. **Karakteristik Berbeda dari ACID:** Karena `POST /api/v1/orders/async` tidak menunggu commit PostgreSQL, throughput `2xx` dan goodput jauh lebih tinggi (~`34.500–42.083` sukses, ~`60–73%` dari 57.275 request) dengan `p50` rendah (`85–176 ms`).
2. **Keunggulan `P0-orch-legacy` pada Jalur Async (`42.083` sukses, `1.099` `5xx` terendah):**
   - Pada `P0`, evaluasi paralel menaikkan **`app-backend` ke 8 pod** sekaligus **`app-worker` ke 10 pod**, sehingga mampu menyerap lonjakan 1.000 RPS ke Redis (`XADD`) dengan HTTP `5xx` terendah (`1.099` vs `4.016` di `B0` dan `12.252` di `P1`).
3. **Diagnosis Root Cause Anomali `P1-orch-tiered` di Async (`12.252` HTTP `5xx`, `BE_max = 2`):**
   - Berbeda dengan `P0` yang menskalakan backend ke 8 pod, pada `P1-orch-tiered` prioritas hierarki (`db-lock > db-cpu > pool > worker > stateless`) **memblokir evaluasi `stateless` (`app-backend`) ketika bottleneck `worker` / `db-lock` aktif**!
   - Akibatnya, `app-worker` berhasil naik ke **10 pod**, namun **`app-backend` terkunci di 2 pod (`BE_max = 2`)** saat dihantam 1.000 RPS pada *Super-Spike*, memicu `12.252` HTTP `5xx` dan `10.391` timeout!
   - **Temuan Rekayasa Penting:** Pada arsitektur asinkron yang ter-decouple (HTTP ingress $	o$ Redis $	o$ Worker $	o$ DB), simpul **`app-backend` (HTTP producer)** dan **`app-worker` (DB consumer)** harus dievaluasi secara **independen/paralel**, bukan saling memblokir dalam satu rantai prioritas tunggal!
