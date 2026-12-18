# Protokol Eksperimen Open-Loop Matrix & Studi Ablasi (`OPENLOOP_PROTOCOL.md`)

Dokumen ini mendefinisikan protokol eksperimen konfirmatori utama (Section V–VI paper) untuk mengevaluasi **bottleneck-aware tiered orchestrator** (Tier 1–4) terhadap *static baseline* (`B0`), Kubernetes HPA berbasis CPU (`B1`), orchestrator paralel lama (`P0`), serta 4 konfigurasi studi ablasi (`A1–A4`).

---

## 1. Rasional Desain Metodologi Open-Loop

| Keterbatasan Pendekatan *Closed-Loop* (Pilot) | Penyempurnaan pada Protokol *Open-Loop Matrix* | Implementasi |
|---|---|---|
| Generator *closed-loop* mengurangi *offered load* saat server lambat (*coordinated omission*) | Generator ***open-loop* deterministik** (`asyncio` + `aiohttp`, `seed=42`, `uniform`): tepat **57.275 request/run**, latensi dihitung dari waktu kirim terjadwal | [`loadgen/loadgen.py`](./loadgen/loadgen.py) |
| Persentil p95/p99 mencampur `HTTP 429` cepat dengan `2xx` | Latensi dipisah ketat per kelas; metrik utama khusus **`2xx`** disertai **`Goodput`** (`2xx` $\le$ SLO 1.000 ms) | [`loadgen/loadgen.py`](./loadgen/loadgen.py), [`openloop-matrix/analyze.py`](./openloop-matrix/analyze.py) |
| Tanpa reset state antar-run sehingga stok habis & backlog menumpuk | **Full state reset** sebelum setiap run (`reset-app-db.sql`, `FLUSHDB`, netralisasi orchestrator $\to$ restart PgBouncer/Backend/Worker $\to$ target config) + *seeded shuffle* | [`openloop-matrix/reset-state.sh`](./openloop-matrix/reset-state.sh), [`openloop-matrix/run-matrix.sh`](./openloop-matrix/run-matrix.sh) |
| Tidak ada pembanding autoscaler standar Kubernetes | Baseline **`B1-hpa-cpu`** (HPA CPU 70% request, 2–8 replika, `+2 pod/15 s`) | [`openloop-matrix/k8s/hpa-cpu.yaml`](./openloop-matrix/k8s/hpa-cpu.yaml) |
| Jalur jaringan baseline dan orchestrator berbeda | `B0` dan `B1` melewati proxy orchestrator mode **`ORCH_MODE=passthrough`** (hop jaringan identik) | `ORCH_MODE=passthrough` |
| Evaluasi paralel seluruh tier (*blind scaling*) | Eskalasi bertingkat ***bottleneck-aware*** (`db-lock > db-cpu > pool > worker > stateless`), maksimal 1 aksi kapasitas/siklus, *grace period* 20 s | `app-architecture/orchestrator/pkg/engine/tiered.go` |
| Aturan statis Tier 2 (`+25`) & Tier 4 (`15 × replika`) | **Tier 2 Little's Law** $P^* = \min(\lceil \lambda W (1+\varepsilon)\rceil, 900)$ ($\lambda$ primer dari `Edge.AdmittedRate`); **Tier 4 Little's Law** $C(t)$ adaptif dengan EWMA $\alpha=0,5$ | `tiered.go`, `pgbouncer_inspector.go` |
| Tier 3 memicu restart pod PostgreSQL | **Tier 3 *in-place vertical scaling*** melalui subresource `pods/resize` (Kubernetes $\ge 1.33$) | `vertical_scaler.go` |
| Tidak ada isolasi kontribusi tiap tier maupun profil SQL | **Studi ablasi `A1–A4`**, `decisions.jsonl`, `pg_stat_statements.csv`, `pgbouncer_show.txt`, dan `pods_after.txt` | [`openloop-matrix/configs/`](./openloop-matrix/configs/), [`openloop-matrix/sql/`](./openloop-matrix/sql/) |
| Fase recovery terlalu singkat (5 s) | Fase *cooldown* diperpanjang menjadi **30 s** (total 143 s/run) untuk mengukur waktu pemulihan | [`scenarios/openloop-order-*.env`](./scenarios/) |

---

## 2. Matriks 8 Konfigurasi × 2 Skenario

### A. Skenario Beban (Profil *Multi-Phase Surge*, 143 s, 57.275 Request/Run)
1. **`S1: openloop-order-standard-acid`** (`POST /api/v1/orders`, single hot product `product_id=3`): transaksi ACID multi-tabel (`UPDATE products` + 3 `INSERT`).
2. **`S2: openloop-order-async-queue`** (`POST /api/v1/orders/async`, single hot product `product_id=1`): ingestion Redis Stream (`HTTP 202`) + pemrosesan batch `app-worker`.

Profil 5 fase: *Warmup* (`5 s @ 25 RPS`) $\to$ *Instant Step* (`20 s @ 100 RPS`) $\to$ *Sinusoidal Oscillation* (`48 s @ 300 ± 100 RPS`, periode `4 s`) $\to$ *Super-Spike* (`40 s @ 1.000 RPS`) $\to$ *Cooldown* (`30 s @ 25 RPS`).

### B. 8 Konfigurasi Eksperimen (`openloop-matrix/configs/`, Selaras Table VII Paper)

| ID Konfigurasi | Mode | T1 | T2 | T3 | T4 | Perbedaan Utama & Tujuan Eksperimen |
|---|---|:---:|:---:|:---:|:---:|---|
| **`B0-static`** | `passthrough` | – | – | – | – | 2 replika statis, pool 25; acuan keruntuhan mentah, batas gagal, & sinyal CPU vs antrean (RQ1, H1) |
| **`B1-hpa-cpu`** | `passthrough` | HPA | – | – | – | Kubernetes HPA CPU 70% (`+2 pod/15 s`); menguji respons autoscaler standar terhadap bottleneck non-CPU (RQ1, RQ3) |
| **`P0-orch-legacy`** | `parallel` | ✓ | `+25` | `rst` | `queue` | Desain paralel pilot: evaluasi semua tier serentak, pool `+25`, Tier 3 restart, shedding antrean `15 × replika` (RQ3) |
| **`P1-orch-tiered`** | `tiered` | ✓ | ✓ | ✓ | ✓ | Metode usulan lengkap: prioritas *downstream-first*, pool & admission Little's Law, Tier 3 *in-place*, grace 20 s (RQ3, H3) |
| **`A1-no-tier2`** | `tiered` | ✓ | – | ✓ | ✓ | `P1` dengan PgBouncer tetap 25; mengisolasi dampak ekspansi pool terhadap *row-lock wait* (RQ2, H2) |
| **`A2-no-tier3`** | `tiered` | ✓ | ✓ | – | ✓ | `P1` dengan PostgreSQL tetap 1 CPU core; mengisolasi kontribusi *in-place vertical scaling* DB (RQ3) |
| **`A3-no-tier4`** | `tiered` | ✓ | ✓ | ✓ | – | Hanya tier kapasitas T1–T3 (tanpa 429); menguji apakah kapasitas saja mampu menjaga goodput SLO (RQ2, RQ3) |
| **`A4-tier4-only`** | `tiered` | – | – | – | ✓ | Hanya Tier 4 (2 replika, pool 25, tanpa jeda grace 20 s); menguji apakah admission murni menjelaskan/melampaui `P1` (RQ2, RQ3) |

---

## 3. Prasyarat & Eksekusi

### A. Deploy Aplikasi & Verifikasi
```bash
cd experiments/src
HOST_IP=<IP_CLUSTER> CLUSTER_NAME=<NAMA_CLUSTER> PGBOUNCER_POOL=25 ./deploy/deploy.sh
HOST_IP=<IP_CLUSTER> ./deploy/test.sh
```
Di mesin klien: `pip install -r requirements-loadgen.txt` dan `./loadgen/client-tuning.sh`.

### B. Smoke Test Wajib (2 Run, ±10 Menit)
```bash
cd experiments/src
HOST_IP=<IP_CLUSTER> REPS=1 \
  SCENARIOS="openloop-order-standard-acid" \
  CONFIGS="B0-static P1-orch-tiered" \
  MATRIX_ID=smoke \
  ./openloop-matrix/run-matrix.sh

python3 ./openloop-matrix/analyze.py ../results/openloop-matrix-runs/smoke --include-all
```

### C. Matriks Utama (80 Run ≈ 7 Jam, Mendukung Resume)
```bash
cd experiments/src
HOST_IP=<IP_CLUSTER> REPS=5 MATRIX_ID=matrix-$(date +%Y%m%d) \
  ./openloop-matrix/run-matrix.sh
```

---

## 4. Reproduksi Tabel & Grafik Paper

```bash
# 1. Ringkasan statistik, uji permutasi + Cliff's delta (P1 vs semua 7 pembanding), & Table VIII-IX LaTeX
python3 experiments/src/openloop-matrix/analyze.py \
  experiments/results/02-main-openloop-matrix \
  --slo-ms 1000 --include-all --out-dir /tmp/paper-repro

# 2. 5 grafik PDF paper (Fig. 2-6) & korelasi Spearman tie-adjusted
python3 experiments/src/openloop-matrix/make_figures.py \
  experiments/results/02-main-openloop-matrix \
  /tmp/paper-repro/runs.csv \
  /tmp/paper-repro/figures
```
