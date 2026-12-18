# Dataset Hasil Pengetesan Aktual (`experiments/results/`)

Direktori ini menyimpan 170 run data eksperimen (~815 MB) yang dipakai di paper (`paper/perbaikan-tugas2-v3/main.tex`) dan analisis pada [`../notebooks/`](../notebooks/). Pengelompokannya mengikuti dua studi di paper:

| Studi (Bagian Paper) | Direktori Dataset | Jumlah Run | Skenario / Konfigurasi | Ukuran |
|---|---|---:|---|---:|
| Studi 1 — Pilot Closed-Loop (Section IV-D) | [`01-pilot-closed-loop/baseline-pool-25/`](./01-pilot-closed-loop/baseline-pool-25/) | 30 run | `acid-order`, `async-order`, `sync-order` × 10 repetisi (`default_pool_size=25`) | ~65 MB |
| Studi 1 — Pilot Closed-Loop (Section IV-D) | [`01-pilot-closed-loop/baseline-pool-100/`](./01-pilot-closed-loop/baseline-pool-100/) | 30 run | `acid-order`, `async-order`, `sync-order` × 10 repetisi (`default_pool_size=100`) | ~66 MB |
| Studi 1 — Pilot Closed-Loop (Section IV-D) | [`01-pilot-closed-loop/parallel-orchestrator/`](./01-pilot-closed-loop/parallel-orchestrator/) | 30 run | `acid-order`, `async-order`, `sync-order` × 10 repetisi (orchestrator paralel awal) | ~79 MB |
| Studi 2 — Matriks Open-Loop Utama (Section V–VI) | [`02-main-openloop-matrix/`](./02-main-openloop-matrix/) | 80 run | `openloop-order-standard-acid` (40 run) & `openloop-order-async-queue` (40 run): 8 konfigurasi (`B0, B1, P0, P1, A1–A4`) × 5 repetisi acak | ~607 MB |
| **Total** | **Seluruh Dataset** | **170 run** | **Dataset Referensi** | **~815 MB** |

---

## Struktur Berkas pada Setiap Folder Run

### Studi 1: Pilot *Closed-Loop* (`01-pilot-closed-loop/*`)
* `workload.csv` — deret waktu per detik (`sent`, `success`, `conflicts`, `failed`, `mean/p50/p95/p99`).
* `summary.json` & `metadata.json` — ringkasan agregat dan metadata skenario/lingkungan.
* `service_metrics.csv` — data Prometheus format long/tidy per `(timestamp, service, pod)`.
* `combined.csv` — gabungan format wide antara workload klien dan metrik Prometheus.
* `metrics/*.csv` — deret waktu per metrik PromQL (CPU, CFS throttling, Linkerd p50/p95/p99, PgBouncer, PostgreSQL, Redis, node I/O).

### Studi 2: Matriks *Open-Loop* Utama (`02-main-openloop-matrix/<skenario>/<konfigurasi>/<run-id>/`)
Selain file di atas, setiap run open-loop juga menyimpan:
* `requests.csv` — log mentah per request (57.275 baris/run: `t_offset_s`, `phase_name`, `class`, `status`, `latency_ms`, `service_ms`, `send_lag_ms`, `within_slo`).
* `decisions.jsonl` & `orchestrator.log` — catatan keputusan MAPE-K tiap 2 detik (tekanan tiap lapisan, aksi tier, batas admission, status shedding).
* `pg_stat_statements.csv` & `pg_stat_database.csv` — profil eksekusi per query SQL dan statistik transaksi `app_db`.
* `pgbouncer_show.txt` — output `SHOW STATS`, `SHOW POOLS`, dan `SHOW CONFIG`.
* `k8s_events.txt`, `hpa.txt`, `pods_after.txt` — status cluster setelah run selesai.

---

## Catatan Transparansi & Integritas Data Arsip (Section VI-G Paper)

Semua file data mentah di `results/` dibiarkan apa adanya (termasuk `environment.txt`, `metadata.json`, dan `matrix.log` dari mesin uji) agar hasil bisa diperiksa ulang:
* **Data klien lengkap 100%:** Semua 80 run di `02-main-openloop-matrix/` punya `requests.csv` (57.275 request) dan `summary.json` yang utuh.
* **Snapshot K8s API kosong pada 9 dari 80 run:** Pada 9 run (ACID: `A4 r5`, `B0 r5`, `P0 r3`; Async: `A1 r1`, `A4 r4`, `B0 r5`, `B1 r1`, `P0 r1`, `P1 r5`), SSH tunnel API Kubernetes terputus tepat setelah run selesai, sehingga `pods_after.txt`, `pg_stat_statements.csv`, `orchestrator.log`, dan `k8s_events.txt` kosong. Khusus `P0` ACID `r3`, `combined.csv` juga tidak ada.
* **Data cAdvisor CPU backend kosong pada sebagian `B0-static`:** `B0` ACID `r2`/`r3` dan `B0` Async `r2` tidak punya seri `cpu_usage__app_backend`. Angka puncak CPU backend di paper (`18,7%` ACID, `27,1%` Async dari limit 1.000m) dihitung tanpa run tersebut (`n=3` dan `n=4`).
* **Run baru disimpan terpisah:** Eksekusi baru dari [`../src/`](../src/) otomatis masuk ke `results/custom-runs/` atau `results/openloop-matrix-runs/` (diabaikan oleh `.gitignore`), sehingga 170 run arsip ini tidak tertimpa.
