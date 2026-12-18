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
	AvgWaitTimeMs  float64 // mean client wait per transaction over the last poll interval (from SHOW STATS deltas)
	ActivePoolSize int64
	MaxWaitTimeMs  float64
	// Little's-law inputs, computed from SHOW STATS counter deltas between polls.
	TxnRate       float64 // lambda: completed transactions per second
	AvgXactTimeMs float64 // W: mean server-side transaction time
	ServerActive  int64   // sv_active
	ClientActive  int64   // cl_active
}

// EdgeStats is measured by the orchestrator's own admission proxy over one
// control window. It is the most direct signal of client-visible latency
// because every API request passes through the proxy.
type EdgeStats struct {
	WindowSec     float64
	ArrivalRate   float64       // requests/s arriving at the proxy (admitted + rejected)
	AdmittedRate  float64       // requests/s forwarded to the backend
	SuccessRate   float64       // 2xx completions/s
	RejectedRate  float64       // 429/s issued by Tier 4
	P50           time.Duration // latency of admitted requests
	P95           time.Duration
	InFlight      int64
	AdmissionCap  int64 // current admission limit (0 = unlimited)
	SamplesInP95  int
}

type PostgresState struct {
	CPUUtilizationPct float64
	BufferCacheHitPct float64
	LockWaitSessions  int64
	DiskIOStallSec    float64
	CurrentCPULimit   string // e.g., "1000m"
	CurrentMemLimit   string // e.g., "1Gi"
	MaxVerticalHit    bool
}

type TelemetrySnapshot struct {
	IngressP95   time.Duration
	Services     map[string]*ServiceMetrics
	RedisBacklog int64
	RedisGrowth  float64
	PgBouncer    PgBouncerState
	Postgres     PostgresState
	Edge         EdgeStats
	IsShedding   bool
}

type ClusterTelemetryState struct {
	mu           sync.RWMutex
	IngressP95   time.Duration
	Services     map[string]*ServiceMetrics
	RedisBacklog int64
	RedisGrowth  float64 // rate of messages per second
	PgBouncer    PgBouncerState
	Postgres     PostgresState
	Edge         EdgeStats
	IsShedding   bool // active status of Tier 4 protective load shedding
}

func NewClusterTelemetryState() *ClusterTelemetryState {
	return &ClusterTelemetryState{
		Services: make(map[string]*ServiceMetrics),
	}
}

func (s *ClusterTelemetryState) Lock() {
	s.mu.Lock()
}

func (s *ClusterTelemetryState) Unlock() {
	s.mu.Unlock()
}

func (s *ClusterTelemetryState) RLock() {
	s.mu.RLock()
}

func (s *ClusterTelemetryState) RUnlock() {
	s.mu.RUnlock()
}

func (s *ClusterTelemetryState) GetSnapshot() TelemetrySnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snap := TelemetrySnapshot{
		IngressP95:   s.IngressP95,
		Services:     make(map[string]*ServiceMetrics),
		RedisBacklog: s.RedisBacklog,
		RedisGrowth:  s.RedisGrowth,
		PgBouncer:    s.PgBouncer,
		Postgres:     s.Postgres,
		Edge:         s.Edge,
		IsShedding:   s.IsShedding,
	}

	for k, v := range s.Services {
		copyMetric := *v
		snap.Services[k] = &copyMetric
	}

	return snap
}
