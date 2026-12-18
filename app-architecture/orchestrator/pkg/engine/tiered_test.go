package engine

import (
	"context"
	"testing"
	"time"

	"github.com/benchmark/orchestrator/pkg/telemetry"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type fakePool struct {
	size  int64
	max   int64
	calls int
}

func (f *fakePool) SetPoolSizeOnTheFly(_ context.Context, n int64) error {
	f.size = n
	f.calls++
	return nil
}
func (f *fakePool) GetMaxPoolSize() int64 { return f.max }

type fakeVertical struct{ up, down int }

func (f *fakeVertical) ScaleUpPostgres(context.Context) error   { f.up++; return nil }
func (f *fakeVertical) ScaleDownPostgres(context.Context) error { f.down++; return nil }

func setupTiered(t *testing.T) (*OrchestrationEngine, *telemetry.ClusterTelemetryState, *fakePool, *fakeVertical) {
	t.Helper()
	e, state, _ := setupTestEngine()
	pool := &fakePool{size: 25, max: 280}
	vert := &fakeVertical{}
	e.pgbTuner = pool
	e.vScaler = vert
	e.cfg.Mode = "tiered"
	e.cfg.EnableTier1, e.cfg.EnableTier2, e.cfg.EnableTier3, e.cfg.EnableTier4 = true, true, true, true
	e.cfg.SLOLatency = time.Second
	e.cfg.AdmissionTargetLatency = 500 * time.Millisecond
	e.cfg.AdmissionMinLimit = 20
	e.cfg.AdmissionMaxGrowth = 1.5
	e.cfg.PoolHeadroom = 0.2
	e.cfg.EngageCycles = 2
	e.cfg.ReleaseCycles = 3
	e.cfg.ReleaseRatio = 0.7
	e.cfg.ActuationGrace = 20 * time.Second
	e.cfg.BackendMaxReplicas = 8
	e.cfg.PostgresLockThreshold = 5
	e.cfg.TuningCooldown = 0
	e.cfg.VerticalScaleCooldown = 0
	return e, state, pool, vert
}

func backendReplicas(t *testing.T, e *OrchestrationEngine) int32 {
	dep, err := e.hScaler.GetReplicasDeployment(context.Background(), "app-backend")
	if err != nil {
		t.Fatal(err)
	}
	return dep
}

// Lock-bound database (the ACID hot-SKU case): no stateless scale-out, no pool
// growth, Tier 4 engages after EngageCycles cycles of SLO violation.
func TestTieredLockBoundGoesStraightToAdmission(t *testing.T) {
	e, s, pool, _ := setupTiered(t)
	s.Lock()
	s.Services["app-backend"].InMeshLatencyP95 = 2 * time.Second // high latency, cold CPU (paradox)
	s.PgBouncer.WaitingClients = 40
	s.Postgres.LockWaitSessions = 24
	s.Edge = telemetry.EdgeStats{P95: 5 * time.Second, SamplesInP95: 100, AdmittedRate: 60, ArrivalRate: 300}
	s.Unlock()

	e.EvaluateAndMitigate(context.Background())
	if s.GetSnapshot().IsShedding {
		t.Fatal("must not engage on the first violating cycle (hysteresis)")
	}
	e.EvaluateAndMitigate(context.Background())
	if !s.GetSnapshot().IsShedding {
		t.Fatal("Tier 4 must engage when the bottleneck is lock-bound and SLO is violated")
	}
	if r := backendReplicas(t, e); r != 2 {
		t.Errorf("backend must not be scaled when the bottleneck is downstream, got %d", r)
	}
	if pool.calls != 0 {
		t.Errorf("pool must not grow under lock contention, got %d calls", pool.calls)
	}
	// C = ceil(60 req/s * 0.5 s) = 30
	if c := e.loadShedder.GetMaxEmergencyQueue(); c != 30 {
		t.Errorf("admission limit = %d, want 30", c)
	}
}

// Pool-bound: Little's law sizes the pool, and Tier 4 waits for the grace period.
func TestTieredPoolUsesLittlesLaw(t *testing.T) {
	e, s, pool, _ := setupTiered(t)
	s.Lock()
	s.PgBouncer.ActivePoolSize = 25
	s.PgBouncer.WaitingClients = 30
	s.PgBouncer.AvgXactTimeMs = 400 // W = 0.4 s
	s.Edge = telemetry.EdgeStats{P95: 3 * time.Second, SamplesInP95: 100, AdmittedRate: 200, ArrivalRate: 200}
	s.Unlock()

	e.EvaluateAndMitigate(context.Background())
	// P* = ceil(200 * 0.4 * 1.2) = 96
	if pool.size != 96 {
		t.Fatalf("pool size = %d, want 96", pool.size)
	}
	e.EvaluateAndMitigate(context.Background())
	if s.GetSnapshot().IsShedding {
		t.Error("Tier 4 must wait for the actuation grace period after a capacity action")
	}
}

// CPU-bound stateless layer: scale out, never shed while capacity remains.
func TestTieredStatelessScalesOut(t *testing.T) {
	e, s, _, _ := setupTiered(t)
	s.Lock()
	s.Services["app-backend"].CPUUsageMillicores = 2 * 450 // 450m per pod, threshold 400m
	s.Edge = telemetry.EdgeStats{P95: 300 * time.Millisecond, SamplesInP95: 100, AdmittedRate: 100, ArrivalRate: 100}
	s.Unlock()
	e.EvaluateAndMitigate(context.Background())
	if r := backendReplicas(t, e); r != 4 {
		t.Errorf("backend replicas = %d, want 4", r)
	}
	if s.GetSnapshot().IsShedding {
		t.Error("must not shed when SLO is met")
	}
}

// Release needs low rejection share and low latency for ReleaseCycles cycles.
func TestTieredReleaseHysteresis(t *testing.T) {
	e, s, _, _ := setupTiered(t)
	s.Lock()
	s.Postgres.LockWaitSessions = 24
	s.Edge = telemetry.EdgeStats{P95: 4 * time.Second, SamplesInP95: 100, AdmittedRate: 50, ArrivalRate: 500}
	s.Unlock()
	e.EvaluateAndMitigate(context.Background())
	e.EvaluateAndMitigate(context.Background())
	if !s.GetSnapshot().IsShedding {
		t.Fatal("expected shedding")
	}
	s.Lock()
	s.Postgres.LockWaitSessions = 0
	s.Edge = telemetry.EdgeStats{P95: 200 * time.Millisecond, SamplesInP95: 100, AdmittedRate: 25, ArrivalRate: 25}
	s.Unlock()
	for i := 0; i < 2; i++ {
		e.EvaluateAndMitigate(context.Background())
		if !s.GetSnapshot().IsShedding {
			t.Fatalf("released too early at cycle %d", i+1)
		}
	}
	e.EvaluateAndMitigate(context.Background())
	if s.GetSnapshot().IsShedding {
		t.Error("expected release after 3 calm cycles")
	}
}

// Ablation: with Tier 4 disabled nothing is shed.
func TestTieredAblationNoTier4(t *testing.T) {
	e, s, _, _ := setupTiered(t)
	e.cfg.EnableTier4 = false
	s.Lock()
	s.Postgres.LockWaitSessions = 24
	s.Edge = telemetry.EdgeStats{P95: 4 * time.Second, SamplesInP95: 100, AdmittedRate: 50, ArrivalRate: 500}
	s.Unlock()
	for i := 0; i < 4; i++ {
		e.EvaluateAndMitigate(context.Background())
	}
	if s.GetSnapshot().IsShedding {
		t.Error("Tier 4 disabled but shedding engaged")
	}
}

// Passthrough baseline never acts.
func TestPassthroughNeverActs(t *testing.T) {
	e, s, pool, _ := setupTiered(t)
	e.cfg.Mode = "passthrough"
	s.Lock()
	s.Services["app-backend"].CPUUsageMillicores = 5000
	s.Postgres.LockWaitSessions = 24
	s.Edge = telemetry.EdgeStats{P95: 4 * time.Second, SamplesInP95: 100}
	s.Unlock()
	for i := 0; i < 3; i++ {
		e.EvaluateAndMitigate(context.Background())
	}
	dep, _ := e.hScaler.GetReplicasDeployment(context.Background(), "app-backend")
	if dep != 2 || pool.calls != 0 || s.GetSnapshot().IsShedding {
		t.Error("passthrough must not act")
	}
	_ = metav1.GetOptions{}
}
