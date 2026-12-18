package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"time"

	"github.com/benchmark/orchestrator/pkg/actuators"
	"github.com/benchmark/orchestrator/pkg/metrics"
)

// ---------------------------------------------------------------------------
// Bottleneck-aware tiered escalation (ORCH_MODE=tiered)
//
// Formal model (matches Section "Proposed Method" of the paper draft):
//
//   x(t)   = metric vector sampled every control interval Delta
//   p_l(t) = max_k x_{l,k}(t) / theta_{l,k}    normalised pressure of layer l
//   c*(t)  = first layer in the root-cause order
//              db-lock > db-cpu > pool > worker > stateless
//            whose pressure exceeds 1 (downstream first, because downstream
//            saturation propagates upstream as queueing delay)
//   a*(t)  = the single capacity tier mapped to c*:
//              stateless/worker -> T1, pool -> T2, db-cpu -> T3, db-lock -> none
//            executed only if cap_tau(c*) > 0
//   T4     engages only if  p_edge > 1 for E consecutive cycles
//            AND the last capacity action is older than the actuation grace
//            period g (so with cap(c*) = 0 and no pending action it engages
//            immediately, otherwise the cheaper tier is given time first)
//   Pool size (T2):    P* = ceil( lambda * W * (1 + eps) ),  P* <= P_max
//   Admission (T4):    C  = clamp( ceil( X * L_target ), C_min, gamma * C_prev )
//   Release (T4):      rejected/arrived < 5% and p_edge < rho for R cycles
// ---------------------------------------------------------------------------

const (
	layerNone      = "none"
	layerStateless = "stateless"
	layerWorker    = "worker"
	layerPool      = "pool"
	layerDBCPU     = "db-cpu"
	layerDBLock    = "db-lock"
)

var allLayers = []string{layerStateless, layerWorker, layerPool, layerDBCPU, layerDBLock, "edge"}

type tieredState struct {
	violationCycles int
	releaseCycles   int
	lastCapAction   time.Time
	lastTier2       time.Time
	lastTier3       time.Time
	lastScaleIn     time.Time
	tier3Done       bool
	tier3Broken     bool
	admissionCap    int64
	ewmaThroughput  float64
	quietCycles     int
}

// Decision is written as one JSON line per control cycle ("DECISION {...}").
// It is the source for detection time, actuation time and oscillation counts.
type Decision struct {
	Time         string             `json:"t"`
	UnixMs       int64              `json:"unix_ms"`
	Pressure     map[string]float64 `json:"pressure"`
	Bottleneck   string             `json:"bottleneck"`
	Capacity     bool               `json:"capacity_available"`
	Actions      []string           `json:"actions"`
	Shedding     bool               `json:"shedding"`
	AdmissionCap int64              `json:"admission_cap"`
	EdgeP95Ms    float64            `json:"edge_p95_ms"`
	ArrivalRPS   float64            `json:"arrival_rps"`
	SuccessRPS   float64            `json:"success_rps"`
	RejectRPS    float64            `json:"reject_rps"`
	PoolSize     int64              `json:"pool_size"`
	PoolTarget   int64              `json:"pool_target"`
	TxnRate      float64            `json:"pgb_txn_rate"`
	XactMs       float64            `json:"pgb_xact_ms"`
	BackendReps  int32              `json:"backend_replicas"`
	WorkerReps   int32              `json:"worker_replicas"`
}

func ratio(x, theta float64) float64 {
	if theta <= 0 {
		return 0
	}
	return x / theta
}

func (e *OrchestrationEngine) evaluatePassthrough() {
	snap := e.state.GetSnapshot()
	d := Decision{
		Time: time.Now().UTC().Format(time.RFC3339Nano), UnixMs: time.Now().UnixMilli(),
		Bottleneck: "passthrough", Pressure: map[string]float64{},
		EdgeP95Ms: float64(snap.Edge.P95.Microseconds()) / 1000, ArrivalRPS: snap.Edge.ArrivalRate,
		SuccessRPS: snap.Edge.SuccessRate, PoolSize: snap.PgBouncer.ActivePoolSize,
	}
	logDecision(d)
}

// pressures computes p_l(t) for every layer. Caller holds the state lock.
func (e *OrchestrationEngine) pressures() map[string]float64 {
	s := e.state
	p := map[string]float64{}

	if b, ok := s.Services["app-backend"]; ok {
		reps := float64(b.CurrentReplicas)
		if reps < 1 {
			reps = 1
		}
		cpuPerPod := float64(b.CPUUsageMillicores) / reps
		p[layerStateless] = math.Max(
			ratio(float64(b.InMeshLatencyP95), float64(e.cfg.ServiceLatencyThreshold)),
			ratio(cpuPerPod, float64(e.cfg.ServiceCPUThreshold)))
		// stateless latency alone is not a root cause when it is CPU-cold:
		// it is then queueing on a downstream resource (the RQ1 paradox).
		p["stateless-cpu"] = ratio(cpuPerPod, float64(e.cfg.ServiceCPUThreshold))
	}
	p[layerWorker] = math.Max(
		ratio(float64(s.RedisBacklog), float64(e.cfg.WorkerBacklogThreshold)),
		ratio(s.RedisGrowth, e.cfg.WorkerGrowthThreshold))
	p[layerPool] = math.Max(
		ratio(float64(s.PgBouncer.WaitingClients), float64(e.cfg.PgBouncerWaitingThreshold)),
		ratio(s.PgBouncer.AvgWaitTimeMs, e.cfg.PgBouncerWaitTimeThreshold))
	p[layerDBCPU] = ratio(s.Postgres.CPUUtilizationPct, e.cfg.PostgresCPUThreshold)
	p[layerDBLock] = ratio(float64(s.Postgres.LockWaitSessions), float64(e.cfg.PostgresLockThreshold))

	edge := s.Edge.P95
	if s.Edge.SamplesInP95 < 5 && s.IngressP95 > 0 {
		edge = s.IngressP95 // too few proxy samples: fall back to the mesh signal
	}
	p["edge"] = ratio(float64(edge), float64(e.cfg.SLOLatency))
	return p
}

// bottleneck applies the root-cause order. Caller holds the state lock.
func bottleneck(p map[string]float64) string {
	switch {
	case p[layerDBLock] > 1:
		return layerDBLock
	case p[layerDBCPU] > 1:
		return layerDBCPU
	case p[layerPool] > 1:
		return layerPool
	case p[layerWorker] > 1:
		return layerWorker
	case p[layerStateless] > 1:
		return layerStateless
	}
	return layerNone
}

// poolTarget is the Little's-law pool size P* = ceil(lambda * W * (1+eps)).
func (e *OrchestrationEngine) poolTarget() int64 {
	s := e.state
	lambda := s.Edge.AdmittedRate // offered transaction rate seen at the edge (1 txn per order request)
	if lambda <= 0 {
		lambda = s.PgBouncer.TxnRate
	}
	w := s.PgBouncer.AvgXactTimeMs / 1000.0
	if lambda <= 0 || w <= 0 {
		return s.PgBouncer.ActivePoolSize + 25 // no measurement yet: legacy step
	}
	target := int64(math.Ceil(lambda * w * (1 + e.cfg.PoolHeadroom)))
	if max := e.pgbTuner.GetMaxPoolSize(); target > max {
		target = max
	}
	return target
}

func (e *OrchestrationEngine) evaluateTiered(ctx context.Context) {
	e.state.Lock()
	defer e.state.Unlock()

	now := time.Now()
	s := e.state
	tc := &e.tc
	p := e.pressures()
	c := bottleneck(p)
	var actions []string
	poolTarget := int64(0)

	backend := s.Services["app-backend"]
	worker := s.Services["app-worker"]

	// ---------------- Plan: capacity of the tier mapped to c* -------------
	capacity := false
	switch c {
	case layerStateless:
		capacity = e.cfg.EnableTier1 && backend != nil && backend.CurrentReplicas < e.cfg.BackendMaxReplicas
	case layerWorker:
		capacity = e.cfg.EnableTier1 && worker != nil && worker.CurrentReplicas < 10
	case layerPool:
		poolTarget = e.poolTarget()
		capacity = e.cfg.EnableTier2 &&
			poolTarget > s.PgBouncer.ActivePoolSize &&
			s.PgBouncer.ActivePoolSize < e.pgbTuner.GetMaxPoolSize() &&
			s.Postgres.CPUUtilizationPct < 85.0
	case layerDBCPU:
		capacity = e.cfg.EnableTier3 && !tc.tier3Done && !tc.tier3Broken
	case layerDBLock:
		capacity = false // lock contention is not relieved by more resources
	}

	// ---------------- Execute: one capacity action ------------------------
	if capacity {
		switch c {
		case layerStateless:
			if newRep, ok := e.hScaler.ScaleOut(ctx, "app-backend"); ok {
				backend.CurrentReplicas = newRep
				tc.lastCapAction = now
				actions = append(actions, "T1:scale-out:app-backend")
				metrics.ActionsTotal.WithLabelValues("1", "scale-out-backend").Inc()
			}
			_, isMax, _ := e.hScaler.GetReplicas(ctx, "app-backend")
			backend.MaxReplicasReached = isMax
		case layerWorker:
			if target, ok := e.hScaler.ScaleWorkerDemand(ctx, s.RedisBacklog, s.RedisGrowth); ok {
				worker.CurrentReplicas = target
				tc.lastCapAction = now
				actions = append(actions, "T1:scale-out:app-worker")
				metrics.ActionsTotal.WithLabelValues("1", "scale-out-worker").Inc()
			}
		case layerPool:
			if now.Sub(tc.lastTier2) > e.cfg.TuningCooldown {
				if err := e.pgbTuner.SetPoolSizeOnTheFly(ctx, poolTarget); err == nil {
					s.PgBouncer.ActivePoolSize = poolTarget
					tc.lastTier2, tc.lastCapAction = now, now
					actions = append(actions, "T2:pool-resize")
					metrics.ActionsTotal.WithLabelValues("2", "pool-resize").Inc()
				} else {
					log.Printf("[TIER 2 ERROR] %v", err)
				}
			}
		case layerDBCPU:
			if now.Sub(tc.lastTier3) > e.cfg.VerticalScaleCooldown {
				err := e.vScaler.ScaleUpPostgres(ctx)
				switch {
				case err == nil:
					tc.tier3Done = true
					tc.lastTier3, tc.lastCapAction = now, now
					s.Postgres.MaxVerticalHit = true
					actions = append(actions, "T3:vertical-up")
					metrics.ActionsTotal.WithLabelValues("3", "vertical-up").Inc()
				case errors.Is(err, actuators.ErrTier3Unavailable):
					tc.tier3Broken = true
					log.Printf("[TIER 3 UNAVAILABLE] %v -> treated as zero capacity", err)
				default:
					log.Printf("[TIER 3 ERROR] %v", err)
				}
			}
		}
	}

	// ---------------- Tier 4: admission control ---------------------------
	if p["edge"] > 1 {
		tc.violationCycles++
	} else {
		tc.violationCycles = 0
	}
	// A capacity action that was just issued (pod start-up, pool resize) gets
	// ActuationGrace to take effect before requests are rejected.
	graceOver := now.Sub(tc.lastCapAction) > e.cfg.ActuationGrace
	if !s.IsShedding && e.cfg.EnableTier4 && tc.violationCycles >= e.cfg.EngageCycles && graceOver {
		tc.ewmaThroughput = s.Edge.AdmittedRate
		tc.admissionCap = 0
		e.updateAdmissionCap()
		e.loadShedder.EnableAdaptiveShedding(true)
		s.IsShedding = true
		tc.releaseCycles = 0
		actions = append(actions, "T4:engage")
		metrics.ActionsTotal.WithLabelValues("4", "engage").Inc()
	} else if s.IsShedding {
		e.updateAdmissionCap()
		rejectShare := 0.0
		if s.Edge.ArrivalRate > 0 {
			rejectShare = s.Edge.RejectedRate / s.Edge.ArrivalRate
		}
		if rejectShare < 0.05 && p["edge"] < e.cfg.ReleaseRatio {
			tc.releaseCycles++
		} else {
			tc.releaseCycles = 0
		}
		if tc.releaseCycles >= e.cfg.ReleaseCycles {
			e.loadShedder.EnableAdaptiveShedding(false)
			s.IsShedding = false
			actions = append(actions, "T4:release")
			metrics.ActionsTotal.WithLabelValues("4", "release").Inc()
		}
	}

	// ---------------- Scale-in during quiet periods ------------------------
	if c == layerNone && p["edge"] < 0.5 && !s.IsShedding {
		tc.quietCycles++
	} else {
		tc.quietCycles = 0
	}
	if tc.quietCycles >= 3 && now.Sub(tc.lastScaleIn) > e.cfg.ScaleDownCooldown {
		for _, name := range []string{"app-backend", "app-worker"} {
			if m, ok := s.Services[name]; ok && m.CurrentReplicas > 2 {
				if rep, ok := e.hScaler.ScaleIn(ctx, name, 2); ok {
					m.CurrentReplicas, m.MaxReplicasReached = rep, false
					tc.lastScaleIn = now
					actions = append(actions, "T1:scale-in:"+name)
					metrics.ActionsTotal.WithLabelValues("1", "scale-in").Inc()
				}
			}
		}
		if tc.tier3Done && now.Sub(tc.lastTier3) > e.cfg.VerticalScaleCooldown {
			if err := e.vScaler.ScaleDownPostgres(ctx); err == nil {
				tc.tier3Done, tc.lastTier3 = false, now
				s.Postgres.MaxVerticalHit = false
				actions = append(actions, "T3:vertical-down")
				metrics.ActionsTotal.WithLabelValues("3", "vertical-down").Inc()
			}
		}
	}

	// ---------------- Knowledge: export + decision log --------------------
	for _, l := range allLayers {
		metrics.LayerPressure.WithLabelValues(l).Set(p[l])
		v := 0.0
		if l == c {
			v = 1
		}
		metrics.Bottleneck.WithLabelValues(l).Set(v)
	}
	d := Decision{
		Time: now.UTC().Format(time.RFC3339Nano), UnixMs: now.UnixMilli(),
		Pressure: p, Bottleneck: c, Capacity: capacity, Actions: actions,
		Shedding: s.IsShedding, AdmissionCap: tc.admissionCap,
		EdgeP95Ms:  float64(s.Edge.P95.Microseconds()) / 1000,
		ArrivalRPS: s.Edge.ArrivalRate, SuccessRPS: s.Edge.SuccessRate, RejectRPS: s.Edge.RejectedRate,
		PoolSize: s.PgBouncer.ActivePoolSize, PoolTarget: poolTarget,
		TxnRate: s.PgBouncer.TxnRate, XactMs: s.PgBouncer.AvgXactTimeMs,
	}
	if backend != nil {
		d.BackendReps = backend.CurrentReplicas
	}
	if worker != nil {
		d.WorkerReps = worker.CurrentReplicas
	}
	logDecision(d)
}

// updateAdmissionCap applies C = clamp(ceil(X * L_target), C_min, gamma*C_prev),
// where X is an EWMA of the admitted throughput measured at the proxy.
// With in-flight N close to C, X ~= N/R and the rule reduces to
// C_next = C * L_target / R: the limit grows while latency is below target and
// shrinks when it is above, converging to R = L_target (Little's law).
// Caller holds the state lock.
func (e *OrchestrationEngine) updateAdmissionCap() {
	tc := &e.tc
	x := e.state.Edge.AdmittedRate
	if tc.ewmaThroughput == 0 {
		tc.ewmaThroughput = x
	} else {
		tc.ewmaThroughput = 0.5*tc.ewmaThroughput + 0.5*x
	}
	c := int64(math.Ceil(tc.ewmaThroughput * e.cfg.AdmissionTargetLatency.Seconds()))
	if tc.admissionCap > 0 {
		if max := int64(math.Ceil(float64(tc.admissionCap) * e.cfg.AdmissionMaxGrowth)); c > max {
			c = max
		}
	}
	if c < e.cfg.AdmissionMinLimit {
		c = e.cfg.AdmissionMinLimit
	}
	tc.admissionCap = c
	e.loadShedder.SetMaxEmergencyQueue(c)
}

func logDecision(d Decision) {
	if b, err := json.Marshal(d); err == nil {
		log.Printf("DECISION %s", b)
	}
}
