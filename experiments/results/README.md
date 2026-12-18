# Dataset Hasil Pengetesan Aktual (`experiments/results/`)

Direktori ini menyimpan seluruh **170 run eksperimen resmi** (~815 MB) yang menjadi dasar empiris pada paper (`paper/perbaikan-tugas2-v3/main.tex`) serta seluruh analisis pada [`../notebooks/`](../notebooks/), dikelompokkan mengikuti dua studi berjenjang pada paper:

| Studi (Bagian Paper) | Direktori Dataset | Jumlah Run | Skenario / Konfigurasi | Ukuran |
|---|---|---:|---|---:|
| **Studi 1 — Pilot *Closed-Loop* (Section IV-D)** | [`01-pilot-closed-loop/baseline-pool-25/`](./01-pilot-closed-loop/baseline-pool-25/) | **30 run** | `acid-order`, `async-order`, `sync-order` × 10 repetisi (`default_pool_size=25`) | ~65 MB |
| **Studi 1 — Pilot *Closed-Loop* (Section IV-D)** | [`01-pilot-closed-loop/baseline-pool-100/`](./01-pilot-closed-loop/baseline-pool-100/) | **30 run** | `acid-order`, `async-order`, `sync-order` × 10 repetisi (`default_pool_size=100`) | ~66 MB |
| **Studi 1 — Pilot *Closed-Loop* (Section IV-D)** | [`01-pilot-closed-loop/parallel-orchestrator/`](./01-pilot-closed-loop/parallel-orchestrator/) | **30 run** | `acid-order`, `async-order`, `sync-order` × 10 repetisi (orchestrator paralel awal) | ~79 MB |
| **Studi 2 — Matriks *Open-Loop* Utama (Section V–VI)** | [`02-main-openloop-matrix/`](./02-main-openloop-matrix/) | **80 run** | `openloop-order-standard-acid` (40 run) & `openloop-order-async-queue` (40 run): 8 konfigurasi (`B0, B1, P0, P1, A1–A4`) × 5 repetisi teracak | ~607 MB |
| **Total** | **Seluruh Dataset Penelitian** | **170 run** | **Dataset Referensi Lengkap** | **~815 MB** |

---

## Struktur Berkas pada Setiap Folder Run

### Studi 1: Pilot *Closed-Loop* (`01-pilot-closed-loop/*`)
* `workload.csv` — deret waktu per detik (`sent`, `success`, `conflicts`, `failed`, `mean/p50/p95/p99`).
* `summary.json` & `metadata.json` — ringkasan agregat dan metadata skenario/lingkungan.
* `service_metrics.csv` — dataset *long/tidy* Prometheus per `(timestamp, service, pod)`.
* `combined.csv` — gabungan *wide* workload klien + metrik Prometheus seluruh layanan.
* `metrics/*.csv` — deret waktu granular per metrik PromQL (CPU, CFS throttling, Linkerd p50/p95/p99, PgBouncer, PostgreSQL, Redis, node I/O).

### Studi 2: Matriks *Open-Loop* Utama (`02-main-openloop-matrix/<skenario>/<konfigurasi>/<run-id>/`)
Selain berkas di atas, setiap run *open-loop* menambahkan artefak forensik lengkap:
* `requests.csv` — catatan mentah per-request (**57.275 baris/run**: `t_offset_s`, `phase_name`, `class`, `status`, `latency_ms`, `service_ms`, `send_lag_ms`, `within_slo`).
* `decisions.jsonl` & `orchestrator.log` — jejak keputusan otonom MAPE-K setiap 2 detik (tekanan tiap lapisan, aksi tier, batas admission, status shedding).
* `pg_stat_statements.csv` & `pg_stat_database.csv` — profil eksekusi per query SQL dan statistik transaksi `app_db`.
* `pgbouncer_show.txt` — snapshot `SHOW STATS`, `SHOW POOLS`, dan `SHOW CONFIG`.
* `k8s_events.txt`, `hpa.txt`, `pods_after.txt` — snapshot status kluster pasca-run.

---

## Catatan Transparansi & Integritas Data Arsip (Section VI-G Paper)

Seluruh berkas pengukuran mentah di dalam `results/` dipertahankan **apa adanya tanpa modifikasi isi** (termasuk `environment.txt`, `metadata.json`, dan `matrix.log` dari mesin pengujian asal) guna menjamin keaslian audit ilmiah:
* **Data klien 100% lengkap:** Seluruh 80 run pada `02-main-openloop-matrix/` memiliki `requests.csv` (57.275 request) dan `summary.json` lengkap.
* **Snapshot K8s API hilang pasca-run (9 dari 80 run):** Pada 9 run (ACID: `A4 r5`, `B0 r5`, `P0 r3`; Async: `A1 r1`, `A4 r4`, `B0 r5`, `B1 r1`, `P0 r1`, `P1 r5`), SSH tunnel API Kubernetes sempat terputus tepat setelah run berakhir sehingga `pods_after.txt`, `pg_stat_statements.csv`, `orchestrator.log`, dan `k8s_events.txt` kosong/tidak terekam; khusus `P0` ACID `r3` juga tidak memiliki `combined.csv`.
* **Scrape cAdvisor CPU backend kosong pada `B0-static`:** `B0` ACID `r2`/`r3` dan `B0` Async `r2` tidak memiliki seri `cpu_usage__app_backend`; perhitungan puncak CPU backend pada paper (`18,7%` ACID, `27,1%` Async dari limit 1.000m) mengecualikan run tanpa telemetri tersebut (`n=3` dan `n=4`).
* **Isolasi run baru:** Eksekusi baru melalui [`../src/`](../src/) otomatis tersimpan ke `results/custom-runs/` atau `results/openloop-matrix-runs/` (diabaikan oleh `.gitignore`), sehingga dataset referensi 170 run ini tidak pernah tertimpa.
