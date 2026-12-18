package engine

import (
	"context"
	"log"
	"time"

	"github.com/benchmark/orchestrator/pkg/actuators"
	"github.com/benchmark/orchestrator/pkg/config"
	"github.com/benchmark/orchestrator/pkg/telemetry"
)

// PoolTuner is the Tier 2 actuator (implemented by actuators.PgBouncerTuner).
type PoolTuner interface {
	SetPoolSizeOnTheFly(ctx context.Context, targetPoolSize int64) error
	GetMaxPoolSize() int64
}

// VerticalActuator is the Tier 3 actuator (implemented by actuators.VerticalScaler).
type VerticalActuator interface {
	ScaleUpPostgres(ctx context.Context) error
	ScaleDownPostgres(ctx context.Context) error
}

type OrchestrationEngine struct {
	cfg          config.Config
	state        *telemetry.ClusterTelemetryState
	hScaler      *actuators.HorizontalScaler
	vScaler      VerticalActuator
	pgbTuner     PoolTuner
	loadShedder  *actuators.LoadShedder
	targetP99RTT time.Duration

	// tiered-mode controller state (see tiered.go)
	tc tieredState

	// Cooldown timestamps to prevent flapping
	lastScaleDownTime   time.Time
	lastTuningTime      time.Time
	lastVerticalTime    time.Time
	verticalScaledUp    bool
	lastObservedPoolCap int64
}

func NewOrchestrationEngine(
	cfg config.Config,
	state *telemetry.ClusterTelemetryState,
	hScaler *actuators.HorizontalScaler,
	vScaler VerticalActuator,
	pgbTuner PoolTuner,
	loadShedder *actuators.LoadShedder,
) *OrchestrationEngine {
	return &OrchestrationEngine{
		cfg:                 cfg,
		state:               state,
		hScaler:             hScaler,
		vScaler:             vScaler,
		pgbTuner:            pgbTuner,
		loadShedder:         loadShedder,
		targetP99RTT:        cfg.TargetP99RTT,
		lastObservedPoolCap: 25,
	}
}

// EvaluateAndMitigate runs one Analyze-Plan-Execute step of the MAPE-K loop.
// The behaviour depends on cfg.Mode:
//   - "tiered" (default in LoadConfig): bottleneck-aware escalation, tiered.go
//   - "passthrough": no control action (fair static baseline)
//   - "parallel" or "": legacy v10-v13 logic below, unchanged for reproducibility
func (e *OrchestrationEngine) EvaluateAndMitigate(ctx context.Context) {
	switch e.cfg.Mode {
	case "tiered":
		e.evaluateTiered(ctx)
	case "passthrough":
		e.evaluatePassthrough()
	default:
		e.evaluateParallel(ctx)
	}
}

// evaluateParallel is the v10-v13 logic: all tiers are evaluated in the same
// cycle and Tier 4 engages as soon as the backend reaches 8 replicas.
func (e *OrchestrationEngine) evaluateParallel(ctx context.Context) {
	e.state.Lock()
	defer e.state.Unlock()

	now := time.Now()

	// =========================================================================
	// TIER 1: HORIZONTAL SCALE-OUT (STATELESS SERVICES)
	// =========================================================================

	// 1.1 Worker Bottleneck Detection (Redis Stream Backlog & Growth Rate)
	if e.state.RedisGrowth > e.cfg.WorkerGrowthThreshold || e.state.RedisBacklog > e.cfg.WorkerBacklogThreshold {
		log.Printf("[TIER 1 DETECTED] Worker bottleneck (Backlog: %d, Growth: %.1f msg/s)",
			e.state.RedisBacklog, e.state.RedisGrowth)
		target, _ := e.hScaler.ScaleWorkerDemand(ctx, e.state.RedisBacklog, e.state.RedisGrowth)
		if wMetric, ok := e.state.Services["app-worker"]; ok {
			if target > 0 {
				wMetric.CurrentReplicas = target
			}
			_, isMax, _ := e.hScaler.GetReplicas(ctx, "app-worker")
			wMetric.MaxReplicasReached = isMax || target >= 10
		}
	} else if e.state.RedisGrowth == 0 && e.state.RedisBacklog < 500 {
		// Scale in during quiet periods
		if now.Sub(e.lastScaleDownTime) > e.cfg.ScaleDownCooldown {
			if _, scaled := e.hScaler.ScaleIn(ctx, "app-worker", 2); scaled {
				e.lastScaleDownTime = now
				if wMetric, ok := e.state.Services["app-worker"]; ok {
					wMetric.CurrentReplicas = 2
					wMetric.MaxReplicasReached = false
				}
			}
		}
	}

	// 1.2 Backend & Frontend Bottleneck Detection
	for svcName, m := range e.state.Services {
		if svcName == "app-worker" {
			continue
		}

		if m.InMeshLatencyP95 > e.cfg.ServiceLatencyThreshold || m.CPUUsageMillicores > e.cfg.ServiceCPUThreshold {
			log.Printf("[TIER 1 DETECTED] %s bottleneck (p95: %v, CPU: %dm)",
				svcName, m.InMeshLatencyP95, m.CPUUsageMillicores)
			newRep, scaled := e.hScaler.ScaleOut(ctx, svcName)
			if scaled {
				m.CurrentReplicas = newRep
			}
			_, isMax, _ := e.hScaler.GetReplicas(ctx, svcName)
			m.MaxReplicasReached = isMax
		} else if m.InMeshLatencyP95 < (e.cfg.ServiceLatencyThreshold/2) && m.CPUUsageMillicores < (e.cfg.ServiceCPUThreshold/3) {
			// Quiet period: normalize back to 2 replicas if cooldown passed
			if now.Sub(e.lastScaleDownTime) > e.cfg.ScaleDownCooldown && m.CurrentReplicas > 2 {
				newRep, scaled := e.hScaler.ScaleIn(ctx, svcName, 2)
				if scaled {
					e.lastScaleDownTime = now
					m.CurrentReplicas = newRep
					m.MaxReplicasReached = false
				}
			}
		}
	}

	// =========================================================================
	// TIER 2: ON-THE-FLY RUNTIME PARAMETER TUNING (PGBOUNCER)
	// =========================================================================
	if e.state.PgBouncer.WaitingClients > e.cfg.PgBouncerWaitingThreshold || e.state.PgBouncer.AvgWaitTimeMs > e.cfg.PgBouncerWaitTimeThreshold {
		log.Printf("[TIER 2 DETECTED] PgBouncer pool exhaustion (Waiting: %d clients, WaitTime: %.1fms)",
			e.state.PgBouncer.WaitingClients, e.state.PgBouncer.AvgWaitTimeMs)

		if now.Sub(e.lastTuningTime) > e.cfg.TuningCooldown {
			// Resource Check: Only expand pool size if PostgreSQL CPU utilization is within safe headroom (<85%)
			if e.state.Postgres.CPUUtilizationPct < 85.0 {
				targetPoolSize := e.state.PgBouncer.ActivePoolSize + 25
				maxPoolCap := e.pgbTuner.GetMaxPoolSize()
				if targetPoolSize <= maxPoolCap {
					if err := e.pgbTuner.SetPoolSizeOnTheFly(ctx, targetPoolSize); err == nil {
						e.lastTuningTime = now
						e.state.PgBouncer.ActivePoolSize = targetPoolSize
						e.lastObservedPoolCap = targetPoolSize
						log.Printf("[TIER 2 ACTION] Dynamic scale-up: default_pool_size = %d / %d (Postgres CPU: %.1f%%)",
							targetPoolSize, maxPoolCap, e.state.Postgres.CPUUtilizationPct)
					}
				}
			} else {
				log.Printf("[TIER 2 GUARD] PostgreSQL CPU at %.1f%% (>=85%%). Retaining pool size at %d to prevent CPU thrashing.",
					e.state.Postgres.CPUUtilizationPct, e.state.PgBouncer.ActivePoolSize)
			}
		}
	}

	// =========================================================================
	// TIER 3: VERTICAL SCALE-UP (STATEFUL POSTGRESQL DATABASE)
	// =========================================================================
	if e.state.Postgres.CPUUtilizationPct > e.cfg.PostgresCPUThreshold || e.state.Postgres.LockWaitSessions > e.cfg.PostgresLockThreshold || e.state.Postgres.DiskIOStallSec > e.cfg.PostgresIOStallThreshold {
		log.Printf("[TIER 3 DETECTED] PostgreSQL saturation (CPU: %.1f%%, Locks: %d, IO Stall: %.2fs)",
			e.state.Postgres.CPUUtilizationPct, e.state.Postgres.LockWaitSessions, e.state.Postgres.DiskIOStallSec)

		if !e.verticalScaledUp && now.Sub(e.lastVerticalTime) > e.cfg.VerticalScaleCooldown {
			if err := e.vScaler.ScaleUpPostgres(ctx); err == nil {
				e.lastVerticalTime = now
				e.verticalScaledUp = true
				e.state.Postgres.MaxVerticalHit = true
			}
		}
	}

	// =========================================================================
	// TIER 4: PROTECTIVE LOAD SHEDDING (LAST LINE OF DEFENSE)
	// =========================================================================
	// Dynamically scale emergency queue capacity proportional to backend replica count
	if bMetric, ok := e.state.Services["app-backend"]; ok && bMetric.CurrentReplicas > 0 {
		dynamicQueue := int64(bMetric.CurrentReplicas) * 15
		if dynamicQueue < e.cfg.MaxEmergencyQueue {
			dynamicQueue = e.cfg.MaxEmergencyQueue
		}
		e.loadShedder.SetMaxEmergencyQueue(dynamicQueue)
	}

	// Load shedding is activated IF ingress latency breaches SLO AND the active
	// bottlenecked tier capacities have reached saturation / ceiling.
	allMaxed := e.areAllCapacitiesMaxed()
	if e.state.IngressP95 > e.targetP99RTT && allMaxed {
		log.Printf("[TIER 4 DETECTED] LAST LINE OF DEFENSE: Ingress RTT (%v) > SLO (%v) & capacities saturated. Engaging Protective Load Shedding!",
			e.state.IngressP95, e.targetP99RTT)
		e.loadShedder.EnableAdaptiveShedding(true)
		e.state.IsShedding = true
	} else if e.state.IngressP95 <= e.targetP99RTT && e.state.IsShedding {
		log.Printf("[TIER 4 RELIEF] Ingress RTT (%v) recovered below SLO (%v). Disengaging Load Shedding.",
			e.state.IngressP95, e.targetP99RTT)
		e.loadShedder.EnableAdaptiveShedding(false)
		e.state.IsShedding = false
	}
}

func (e *OrchestrationEngine) areAllCapacitiesMaxed() bool {
	// 1. Check if backend (the active serving stateless service) reached max or near-max capacity
	backendMaxed := false
	backendAtAbsoluteMax := false
	if bMetric, ok := e.state.Services["app-backend"]; ok {
		backendMaxed = bMetric.MaxReplicasReached || bMetric.CurrentReplicas >= 6
		backendAtAbsoluteMax = bMetric.MaxReplicasReached || bMetric.CurrentReplicas >= 8
	}

	// 2. Check if PgBouncer reached max safe pool size or has severe queue backlog
	pgbMaxed := e.state.PgBouncer.ActivePoolSize >= e.pgbTuner.GetMaxPoolSize() || e.state.PgBouncer.WaitingClients > 15

	// 3. Check if database has saturated (vertical max or heavy lock contention)
	dbSaturated := e.state.Postgres.MaxVerticalHit || e.state.Postgres.LockWaitSessions >= 5 || e.state.Postgres.CPUUtilizationPct >= e.cfg.PostgresCPUThreshold

	// 4. Check if worker / async queue has saturated (for async processing)
	workerMaxed := false
	if wMetric, ok := e.state.Services["app-worker"]; ok {
		workerMaxed = wMetric.MaxReplicasReached || wMetric.CurrentReplicas >= 8
	}
	asyncSaturated := workerMaxed && (e.state.RedisBacklog > e.cfg.WorkerBacklogThreshold || e.state.RedisGrowth > e.cfg.WorkerGrowthThreshold)

	// Capacities are maxed when:
	// A) Backend is scaled AND downstream ACID database is saturated
	// B) Backend is scaled AND downstream Async worker pipeline is saturated
	// C) Backend has reached absolute max scaling limit (8 pods) and cannot scale further
	return (backendMaxed && (pgbMaxed || dbSaturated || asyncSaturated)) || backendAtAbsoluteMax
}

func (e *OrchestrationEngine) IsVerticalScaledUp() bool {
	return e.verticalScaledUp
}
