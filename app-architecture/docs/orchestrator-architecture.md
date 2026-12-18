# Spesifikasi Desain Teknis: Holistic Adaptive Cloud Orchestrator
## Arsitektur Self-Healing & Multi-Tier Scaling untuk Kubernetes Microservices

> **Dokumen ini** memuat spesifikasi arsitektur teknis lengkap, desain modul Go, algoritma eskalasi bertingkat (*Tiered Escalation Policy*), serta manifest Kubernetes untuk **Holistic Custom Go Orchestrator**. Sistem ini dirancang untuk mendeteksi bottleneck di seluruh simpul arsitektur (Ingress, Frontend, Backend, Worker, Redis, PgBouncer, PostgreSQL) dan menerapkan mitigasi otonom mulai dari *horizontal scaling*, *on-the-fly parameter tuning*, *vertical scaling*, hingga *protective load shedding* sebagai pertahanan terakhir.

---

## 1. Visi Arsitektur: Closed-Loop MAPE-K Engine

Orchestrator mengadopsi pola baku sistem otonom **MAPE-K (Monitor, Analyze, Plan, Execute, Knowledge)** yang menghubungkan seluruh simpul sistem dalam satu siklus kendali terpadu:

```mermaid
flowchart TD
    subgraph M [1. MONITOR: Unified Cluster Telemetry]
        T_Ingress[Ingress RTT & Socket Backlog]
        T_Front[Frontend Mesh Latency & CPU]
        T_Back[Backend In-Flight & HTTP p95]
        T_Work[Worker Consumer Lag & DLQ]
        T_Red[Redis Memory & Stream Length]
        T_Pgb[PgBouncer Wait Clients & Wait Time]
        T_Pg[Postgres Buffer Hit, Lock Waits, & CPU/IO]
    end

    subgraph A [2. ANALYZE: Bottleneck Identification Engine]
        A_Detect{Node Mana yang Mengalami Saturasi?}
    end

    subgraph P [3. PLAN: Tiered Escalation Policy]
        direction TB
        P1["Tier 1: Horizontal Scale-Out (Stateless Services)"]
        P2["Tier 2: On-the-Fly Dynamic Parameter Tuning (PgBouncer/DB)"]
        P3["Tier 3: Vertical Scale-Up (Stateful Database)"]
        P4["Tier 4: Protective Load Shedding (Pertahanan Terakhir)"]
        
        P1 -->|Kapasitas Maksimal / Gagal| P2
        P2 -->|Masih Jenuh / Batas Pool Mentok| P3
        P3 -->|CPU/RAM Node Host Penuh| P4
    end

    subgraph E [4. EXECUTE: Multi-Target Actuators]
        E_HScale[K8s Client-Go: Scale Replicas]
        E_Tune[PgBouncer Admin Console & PG Exec]
        E_VScale[K8s Patch: In-Place CPU/RAM Resize]
        E_Shed[Ingress Reverse Proxy: Fast 429 Reject]
    end

    subgraph K [5. KNOWLEDGE: Cluster State & Topology Base]
        K_State[(Shared Cluster State, RTT Baselines, & Quota Limits)]
    end

    M --> A
    A --> A_Detect
    A_Detect --> P
    P --> E
    E -.->|Feedback Hasil Tindakan| K
    K -.-> M
```

---

## 2. Matriks Telemetri Simpul & Kebijakan Mitigasi Otonom

Orchestrator mengawasi setiap simpul dalam topologi secara spesifik dan memicu tindakan yang sesuai dengan karakteristik beban:

| Simpul Arsitektur | Tipe Komponen | Indikator Bottleneck Kunci | Aksi Mitigasi Primer | Aksi Eskalasi Sekunder |
|---|---|---|---|---|
| **Ingress Controller** | Stateless Proxy | Active TCP connections, upstream latency gap > 1s | **Tier 1:** Scale-out Ingress Pods | **Tier 4:** Load Shedding (jika node saturasi) |
| **`app-frontend`** | Stateless UI/BFF | In-mesh latency p95 > 250ms, CPU > 75% | **Tier 1:** Scale-out Pods (2 $\to$ $N$) | **Tier 4:** Load Shedding di Ingress |
| **`app-backend`** | Stateless API | In-flight HTTP requests tinggi, p95 > 300ms | **Tier 1:** Scale-out Pods (2 $\to$ $N$) | **Tier 4:** Load Shedding di Ingress |
| **`app-worker`** | Stateless Consumer | Redis Stream lag bertambah ($\Delta \text{Lag} > 0$), PEL tinggi | **Tier 1:** Scale-out Worker Pods (2 $\to$ 10) | Naikkan concurrency per worker |
| **`redis`** | In-Memory Broker | Memory pressure > 80%, command latency | Optimize stream retention (`XTRIM`) | **Tier 3:** Vertical scale RAM Redis |
| **`pgbouncer`** | Connection Pooler | `cl_waiting` > 0, `avg_wait_time` > 50ms | **Tier 2:** *On-the-fly* `SET default_pool_size` | Scale-out PgBouncer pods |
| **`postgres`** | Stateful RDBMS | CPU > 85%, IO stall, lock wait sessions > 5 | **Tier 2:** Dynamic config tuning | **Tier 3:** Vertical scale-up CPU/RAM Pod |
| **Cluster Edge (Semua)** | Gerbang Masuk | Semua Tier 1–3 telah mencapai batas maksimum | — | **Tier 4:** **Dynamic Load Shedding (HTTP 429)** |

---

## 3. Tingkatan Eskalasi Mitigasi (Hierarchical Escalation Policy)

Orchestrator menerapkan prinsip ketat: **"Maksimalkan kapasitas sistem terlebih dahulu; tolak request hanya jika integritas sistem terancam ambruk total."**

```
Beban Meningkat (Surge)
   │
   ├──► [Tier 1] Apakah ada simpul stateless yang jenuh?
   │        └── YA ──► Horizontal Scale-Out (Worker / Backend / Frontend)
   │
   ├──► [Tier 2] Apakah antrian terjadi di connection pool / database?
   │        └── YA ──► On-the-Fly Tuning (Naikkan default_pool_size PgBouncer via TCP Admin)
   │
   ├──► [Tier 3] Apakah Database PostgreSQL kehabisan CPU / Memori?
   │        └── YA ──► Vertical Scale-Up (In-Place Resize CPU/RAM limit PostgreSQL)
   │
   └──► [Tier 4] Apakah semua resource limit & replica ceiling sudah MENTOK?
            └── YA ──► PROTECTIVE LOAD SHEDDING (Fast HTTP 429 + Retry-After)
                       Menjaga p99 tetap < 300 ms bagi request yang lolos.
```

---

## 4. Struktur Repositori & Modul Go (Standard Project Layout)

```
orchestrator/
├── cmd/
│   └── orchestrator/
│       └── main.go                    # Entrypoint, DI, Graceful Shutdown
├── pkg/
│   ├── config/
│   │   └── config.go                  # Ambang batas metrik, batas replika, DB credentials
│   ├── telemetry/
│   │   ├── cluster_state.go           # Shared thread-safe in-memory state seluruh simpul
│   │   ├── prometheus_collector.go    # Scraper metrik dari Prometheus server
│   │   ├── redis_inspector.go         # Direct client untuk cek XINFO GROUPS / XLEN
│   │   └── pgbouncer_inspector.go     # Direct client untuk query SHOW POOLS; SHOW CLIENTS;
│   ├── engine/
│   │   └── analyzer.go                # Evaluasi MAPE-K & pemetaan eskalasi Tier 1-4
│   ├── actuators/
│   │   ├── horizontal_scaler.go       # K8s Client-Go: UpdateScale Deployment
│   │   ├── vertical_scaler.go         # K8s Client-Go: In-Place Resource Patch Pod
│   │   ├── pgbouncer_tuner.go         # TCP PgBouncer Admin: SET default_pool_size / RELOAD
│   │   ├── postgres_tuner.go          # SQL Runtime Tuner: ALTER SYSTEM SET ...
│   │   └── load_shedder.go            # Reverse Proxy HTTP: Adaptive Concurrency 429 Gate
│   └── metrics/
│       └── exporter.go                # Mengekspos metrik internal orchestrator ke Prometheus
├── deployments/
│   ├── rbac.yaml                      # ServiceAccount, ClusterRole, & RoleBinding
│   └── orchestrator-deployment.yaml   # K8s Deployment manifest
├── go.mod
└── go.sum
```

---

## 5. Implementasi Modul Teknis (Go Code Specification)

### 5.1 Shared Cluster State Tracker (`pkg/telemetry/cluster_state.go`)

```go
package telemetry

import (
	"sync"
	"time"
)

type ServiceMetrics struct {
	CPUUsageMillicores int64
	MemoryUsageBytes   int64
	InMeshLatencyP95   time.Duration
	InFlightRequests   int64
	CurrentReplicas    int32
	MaxReplicasReached bool
}

type PgBouncerState struct {
	WaitingClients int64
	AvgWaitTimeMs  float64
	ActivePoolSize int64
	MaxWaitTimeMs  float64
}

type PostgresState struct {
	CPUUtilizationPct float64
	BufferCacheHitPct float64
	LockWaitSessions  int64
	DiskIOStallSec    float64
	CurrentCPULimit   string // misal "1000m"
	CurrentMemLimit   string // misal "1Gi"
	MaxVerticalHit    bool
}

type ClusterTelemetryState struct {
	mu           sync.RWMutex
	IngressP95   time.Duration
	Services     map[string]*ServiceMetrics
	RedisBacklog int64
	RedisGrowth  float64 // laju pesan per detik
	PgBouncer    PgBouncerState
	Postgres     PostgresState
	IsShedding   bool // Status aktif protective load shedding
}

func NewClusterTelemetryState() *ClusterTelemetryState {
	return &ClusterTelemetryState{
		Services: make(map[string]*ServiceMetrics),
	}
}
```

---

### 5.2 Decision Engine: Tiered Escalation Planner (`pkg/engine/analyzer.go`)

```go
package engine

import (
	"context"
	"log"
	"orchestrator/pkg/actuators"
	"orchestrator/pkg/telemetry"
	"time"
)

type OrchestrationEngine struct {
	state        *telemetry.ClusterTelemetryState
	hScaler      *actuators.HorizontalScaler
	vScaler      *actuators.VerticalScaler
	pgbTuner     *actuators.PgBouncerTuner
	loadShedder  *actuators.LoadShedder
	targetP99RTT time.Duration
}

func (e *OrchestrationEngine) EvaluateAndMitigate(ctx context.Context) {
	e.state.mu.Lock()
	defer e.state.mu.Unlock()

	// =========================================================================
	// TIER 1: HORIZONTAL SCALE-OUT (STATELESS SERVICES)
	// =========================================================================
	
	// 1.1 Worker Bottleneck (Redis Stream Backlog & Growth)
	if e.state.RedisGrowth > 20.0 || e.state.RedisBacklog > 5000 {
		log.Printf("[TIER 1] Worker bottleneck terdeteksi (Backlog: %d, Growth: %.1f msg/s)",
			e.state.RedisBacklog, e.state.RedisGrowth)
		e.hScaler.ScaleWorkerDemand(ctx, e.state.RedisBacklog, e.state.RedisGrowth)
	}

	// 1.2 Backend & Frontend Bottleneck (In-Mesh RTT / In-Flight Saturation)
	for svcName, m := range e.state.Services {
		if m.InMeshLatencyP95 > 250*time.Millisecond || m.CPUUsageMillicores > 400 {
			log.Printf("[TIER 1] %s bottleneck terdeteksi (p95: %v, CPU: %dm)",
				svcName, m.InMeshLatencyP95, m.CPUUsageMillicores)
			e.hScaler.ScaleOut(ctx, svcName)
		}
	}

	// =========================================================================
	// TIER 2: ON-THE-FLY RUNTIME PARAMETER TUNING (PGBOUNCER)
	// =========================================================================
	if e.state.PgBouncer.WaitingClients > 10 || e.state.PgBouncer.AvgWaitTimeMs > 50.0 {
		log.Printf("[TIER 2] PgBouncer pool exhaustion terdeteksi (Waiting: %d clients, WaitTime: %.1fms)",
			e.state.PgBouncer.WaitingClients, e.state.PgBouncer.AvgWaitTimeMs)
		
		newPoolSize := e.state.PgBouncer.ActivePoolSize + 25
		if newPoolSize <= 150 { // Batas aman connection pool
			e.pgbTuner.SetPoolSizeOnTheFly(ctx, newPoolSize)
		}
	}

	// =========================================================================
	// TIER 3: VERTICAL SCALE-UP (STATEFUL POSTGRESQL DATABASE)
	// =========================================================================
	if e.state.Postgres.CPUUtilizationPct > 80.0 || e.state.Postgres.DiskIOStallSec > 1.5 {
		log.Printf("[TIER 3] PostgreSQL saturation terdeteksi (CPU: %.1f%%, IO Stall: %.2fs)",
			e.state.Postgres.CPUUtilizationPct, e.state.Postgres.DiskIOStallSec)
		
		if !e.state.Postgres.MaxVerticalHit {
			e.vScaler.ScaleUpPostgres(ctx)
		}
	}

	// =========================================================================
	// TIER 4: PROTECTIVE LOAD SHEDDING (LAST LINE OF DEFENSE)
	// =========================================================================
	// Load shedding HANYA diaktifkan jika RTT ingress meledak DAN seluruh kapasitas
	// tier 1-3 sudah maksimal/tidak mampu meredam lonjakan.
	allMaxed := e.areAllCapacitiesMaxed()
	if e.state.IngressP95 > e.targetP99RTT && allMaxed {
		log.Printf("[TIER 4] PERTAHANAN TERAKHIR: Mengaktifkan Dynamic Load Shedding! Ingress RTT: %v",
			e.state.IngressP95)
		e.loadShedder.EnableAdaptiveShedding(true)
		e.state.IsShedding = true
	} else if e.state.IngressP95 <= e.targetP99RTT {
		e.loadShedder.EnableAdaptiveShedding(false)
		e.state.IsShedding = false
	}
}

func (e *OrchestrationEngine) areAllCapacitiesMaxed() bool {
	// Memeriksa apakah stateless sudah mentok max replica dan DB mentok max resource
	for _, m := range e.state.Services {
		if !m.MaxReplicasReached {
			return false
		}
	}
	return e.state.Postgres.MaxVerticalHit
}
```

---

### 5.3 On-the-Fly PgBouncer Dynamic Tuner (`pkg/actuators/pgbouncer_tuner.go`)

PgBouncer menyediakan *Admin Console* interaktif via port TCP internal (port 6432 pada database virtual `pgbouncer`). Orchestrator dapat mengeksekusi perintah manajemen tanpa restart:

```go
package actuators

import (
	"context"
	"database/sql"
	"fmt"
	"log"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type PgBouncerTuner struct {
	adminDSN string // e.g. "postgres://pgbouncer_admin:secret@pgbouncer:6432/pgbouncer?sslmode=disable"
}

func NewPgBouncerTuner(dsn string) *PgBouncerTuner {
	return &PgBouncerTuner{adminDSN: dsn}
}

func (t *PgBouncerTuner) SetPoolSizeOnTheFly(ctx context.Context, targetPoolSize int64) error {
	db, err := sql.Open("pgx", t.adminDSN)
	if err != nil {
		return fmt.Errorf("failed to connect to pgbouncer admin console: %w", err)
	}
	defer db.Close()

	// 1. Update konfigurasi pool secara runtime
	querySet := fmt.Sprintf("SET default_pool_size = %d;", targetPoolSize)
	if _, err := db.ExecContext(ctx, querySet); err != nil {
		return fmt.Errorf("failed to execute SET default_pool_size: %w", err)
	}

	// 2. Terapkan konfigurasi seketika tanpa memutus koneksi aktif
	if _, err := db.ExecContext(ctx, "RELOAD;"); err != nil {
		return fmt.Errorf("failed to reload pgbouncer config: %w", err)
	}

	log.Printf("[PGBOUNCER TUNED] Berhasil mengubah default_pool_size -> %d on-the-fly", targetPoolSize)
	return nil
}
```

---

### 5.4 Vertical Pod Scaler untuk PostgreSQL (`pkg/actuators/vertical_scaler.go`)

Menggunakan fitur **In-Place Pod Resize** (Kubernetes 1.27+) atau patching spec resource limits pada `StatefulSet/Deployment` PostgreSQL:

```go
package actuators

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

type VerticalScaler struct {
	k8sClient kubernetes.Interface
	namespace string
}

func (v *VerticalScaler) ScaleUpPostgres(ctx context.Context) error {
	// Definisi penambahan resource secara vertikal (CPU: 1 -> 2 Core, RAM: 1Gi -> 2Gi)
	patchData := map[string]interface{}{
		"spec": map[string]interface{}{
			"template": map[string]interface{}{
				"spec": map[string]interface{}{
					"containers": []map[string]interface{}{
						{
							"name": "postgres",
							"resources": map[string]interface{}{
								"limits": map[string]string{
									"cpu":    "2000m",
									"memory": "2Gi",
								},
								"requests": map[string]string{
									"cpu":    "1000m",
									"memory": "1Gi",
								},
							},
						},
					},
				},
			},
		},
	}

	patchBytes, err := json.Marshal(patchData)
	if err != nil {
		return err
	}

	_, err = v.k8sClient.AppsV1().StatefulSets(v.namespace).Patch(
		ctx,
		"postgres",
		types.StrategicMergePatchType,
		patchBytes,
		metav1.PatchOptions{},
	)
	if err != nil {
		return fmt.Errorf("failed to vertically scale postgres: %w", err)
	}

	log.Println("[VERTICAL SCALE] PostgreSQL berhasil di-upgrade vertikal ke CPU: 2000m, Mem: 2Gi")
	return nil
}
```

---

### 5.5 Horizontal Scaler untuk Stateless Services (`pkg/actuators/horizontal_scaler.go`)

```go
package actuators

import (
	"context"
	"log"
	"math"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

type HorizontalScaler struct {
	k8sClient   kubernetes.Interface
	namespace   string
	maxReplicas map[string]int32
}

func (h *HorizontalScaler) ScaleWorkerDemand(ctx context.Context, backlog int64, growthRate float64) {
	// Prediksi kebutuhan pod worker: (Backlog + Growth * BootLag) / KapasitasPerWorker
	projectedBacklog := float64(backlog) + (growthRate * 15.0)
	targetReplicas := int32(math.Ceil(projectedBacklog / (150.0 * 10.0)))
	targetReplicas = int32(math.Max(2, math.Min(float64(targetReplicas), 10)))

	h.applyScale(ctx, "app-worker", targetReplicas)
}

func (h *HorizontalScaler) ScaleOut(ctx context.Context, deploymentName string) {
	scale, err := h.k8sClient.AppsV1().Deployments(h.namespace).GetScale(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		log.Printf("Failed to get scale for %s: %v", deploymentName, err)
		return
	}

	maxLimit := h.maxReplicas[deploymentName]
	if scale.Spec.Replicas < maxLimit {
		newReplicas := scale.Spec.Replicas + 2
		if newReplicas > maxLimit {
			newReplicas = maxLimit
		}
		h.applyScale(ctx, deploymentName, newReplicas)
	}
}

func (h *HorizontalScaler) applyScale(ctx context.Context, deploymentName string, targetReplicas int32) {
	scale, err := h.k8sClient.AppsV1().Deployments(h.namespace).GetScale(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return
	}

	if scale.Spec.Replicas != targetReplicas {
		scale.Spec.Replicas = targetReplicas
		_, err = h.k8sClient.AppsV1().Deployments(h.namespace).UpdateScale(ctx, deploymentName, scale, metav1.UpdateOptions{})
		if err == nil {
			log.Printf("[SCALE-OUT] Deployment %s berhasil diubah ke %d replika", deploymentName, targetReplicas)
		}
	}
}
```

---

### 5.6 Protective Load Shedder: Last Line of Defense (`pkg/actuators/load_shedder.go`)

Modul ini **hanya aktif jika Tier 1, 2, dan 3 telah mencapai titik jenuh maksimum** dan p99 latency tetap melanggar SLO:

```go
package actuators

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
)

type LoadShedder struct {
	proxy             *httputil.ReverseProxy
	active            atomic.Bool
	inFlight          atomic.Int64
	maxEmergencyQueue int64
}

func NewLoadShedder(targetURL *url.URL, maxQueue int64) *LoadShedder {
	return &LoadShedder{
		proxy:             httputil.NewSingleHostReverseProxy(targetURL),
		maxEmergencyQueue: maxQueue,
	}
}

func (s *LoadShedder) EnableAdaptiveShedding(enable bool) {
	s.active.Store(enable)
}

func (s *LoadShedder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Jika Tier 4 aktif dan kuota antrian darurat terlampaui -> Drop seketika (Fast 429)
	if s.active.Load() {
		current := s.inFlight.Add(1)
		defer s.inFlight.Add(-1)

		if current > s.maxEmergencyQueue {
			w.Header().Set("Retry-After", "2")
			w.Header().Set("X-Mitigation-Tier", "Tier-4-Emergency-Load-Shedding")
			http.Error(w, `{"error":"cluster_capacity_exhausted_please_retry_later"}`, http.StatusTooManyRequests)
			return
		}
	}

	// Teruskan request normal jika belum jenuh atau shedding non-aktif
	s.proxy.ServeHTTP(w, r)
}
```

---

## 6. Manifest Kubernetes: RBAC & Deployment

Orchestrator membutuhkan hak akses untuk memanipulasi *Deployment scale* dan *StatefulSet resources* di seluruh namespace `benchmark-env`.

### 6.1 Role-Based Access Control (`deployments/rbac.yaml`)

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: holistic-orchestrator-sa
  namespace: benchmark-env
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: holistic-orchestrator-role
rules:
  # Hak akses Horizontal Scaling (Deployments & ReplicaSets)
  - apiGroups: ["apps"]
    resources: ["deployments", "deployments/scale", "replicasets"]
    verbs: ["get", "list", "watch", "update", "patch"]
  # Hak akses Vertical Scaling (StatefulSets)
  - apiGroups: ["apps"]
    resources: ["statefulsets", "statefulsets/scale"]
    verbs: ["get", "list", "watch", "update", "patch"]
  # Hak akses observasi Pods & Nodes
  - apiGroups: [""]
    resources: ["pods", "services", "nodes"]
    verbs: ["get", "list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: holistic-orchestrator-binding
subjects:
  - kind: ServiceAccount
    name: holistic-orchestrator-sa
    namespace: benchmark-env
roleRef:
  kind: ClusterRole
  name: holistic-orchestrator-role
  apiGroup: rbac.authorization.k8s.io
```

### 6.2 Deployment Manifest Orchestrator (`deployments/orchestrator-deployment.yaml`)

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: holistic-orchestrator
  namespace: benchmark-env
  labels:
    app: holistic-orchestrator
spec:
  replicas: 1
  selector:
    matchLabels:
      app: holistic-orchestrator
  template:
    metadata:
      labels:
        app: holistic-orchestrator
    spec:
      serviceAccountName: holistic-orchestrator-sa
      containers:
        - name: orchestrator
          image: holistic-orchestrator:latest
          imagePullPolicy: IfNotPresent
          ports:
            - name: http-ingress
              containerPort: 8080
            - name: metrics
              containerPort: 9090
          env:
            - name: PROMETHEUS_URL
              value: "http://prometheus-k8s.monitoring.svc.cluster.local:9090"
            - name: TARGET_BACKEND_URL
              value: "http://app-backend.benchmark-env.svc.cluster.local:8000"
            - name: REDIS_ADDR
              value: "redis.benchmark-env.svc.cluster.local:6379"
            - name: PGBOUNCER_ADMIN_DSN
              value: "postgres://postgres:benchmark_pass@pgbouncer.benchmark-env.svc.cluster.local:6432/pgbouncer?sslmode=disable"
            - name: K8S_NAMESPACE
              value: "benchmark-env"
            - name: TARGET_P99_RTT_MS
              value: "300"
          resources:
            requests:
              cpu: 100m
              memory: 64Mi
            limits:
              cpu: 500m
              memory: 128Mi
```

---

## 7. Rangkuman Siklus Tindakan Otonom

```
[Beban Surge Masuk (1000 RPS)]
         │
         ├──► Evaluasi Metrik per Simpul (Setiap 2 detik)
         │
         ├──► 1. Frontend / Backend / Worker Bottleneck?
         │         └──► [AKSI] Horizontal Scale-Out (Pod 2 -> 4 -> 8 -> 10)
         │
         ├──► 2. PgBouncer Antri (Waiting Clients > 10)?
         │         └──► [AKSI] On-the-Fly Tuning: SET default_pool_size = 100; RELOAD;
         │
         ├──► 3. PostgreSQL CPU / Memory Mentok?
         │         └──► [AKSI] Vertical Scale-Up: Patch CPU 1000m -> 2000m, RAM 1Gi -> 2Gi
         │
         └──► 4. Beban Melampaui Batas Maksimum Seluruh Infrastruktur?
                   └──► [AKSI TERAKHIR] Dynamic Load Shedding: Tolak kelebihan beban via HTTP 429
                        Menjamin request yang lolos tetap memenuhi SLO (<300 ms).
```

---

## Referensi Terkait

- Sintesis Analisis Keseluruhan (170 Run): [`analisa-final.md`](../../experiments/notebooks/analisa-final.md)
- Protokol Eksperimen Open-Loop Matrix & Ablasi: [`OPENLOOP_PROTOCOL.md`](../../experiments/src/OPENLOOP_PROTOCOL.md)
- Manifest Deployment Kubernetes Orchestrator: [`08-holistic-orchestrator.yaml`](../k8s/08-holistic-orchestrator.yaml)
