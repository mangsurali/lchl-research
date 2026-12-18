package actuators

import (
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/benchmark/orchestrator/pkg/metrics"
	"github.com/benchmark/orchestrator/pkg/telemetry"
)

// maxLatencySamples bounds the per-window latency reservoir.
const maxLatencySamples = 8192

// LoadShedder is the orchestrator's inline admission proxy (Tier 4 actuator).
//
// v3 changes:
//   - it measures client-visible latency, arrival rate and success rate of
//     every request it forwards (SnapshotWindow), so the control loop no longer
//     depends only on a 30 s Prometheus rate window;
//   - the admission limit is set by the engine every control cycle
//     (Little's law, see engine.admissionLimit) instead of a fixed
//     "replicas x 15" rule.
type LoadShedder struct {
	proxy             *httputil.ReverseProxy
	targetURL         *url.URL
	active            atomic.Bool
	inFlight          atomic.Int64
	maxEmergencyQueue atomic.Int64
	rejectedCount     atomic.Int64
	passedCount       atomic.Int64

	// window counters (reset by SnapshotWindow)
	winMu       sync.Mutex
	winStart    time.Time
	winArrived  int64
	winAdmitted int64
	winRejected int64
	winSuccess  int64
	winLat      []float64 // ms, admitted requests only
	winSeen     int64     // admitted completions seen (for reservoir sampling)
}

func NewLoadShedder(targetURL *url.URL, maxQueue int64) *LoadShedder {
	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	proxy.Transport = &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          2000,
		MaxIdleConnsPerHost:   1000,
		MaxConnsPerHost:       2000,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	ls := &LoadShedder{
		proxy:     proxy,
		targetURL: targetURL,
		winStart:  time.Now(),
	}
	ls.maxEmergencyQueue.Store(maxQueue)
	return ls
}

func (s *LoadShedder) SetMaxEmergencyQueue(maxQueue int64) {
	s.maxEmergencyQueue.Store(maxQueue)
	metrics.AdmissionLimit.Set(float64(maxQueue))
}

func (s *LoadShedder) GetMaxEmergencyQueue() int64 {
	return s.maxEmergencyQueue.Load()
}

func (s *LoadShedder) EnableAdaptiveShedding(enable bool) {
	wasActive := s.active.Swap(enable)
	if !wasActive && enable {
		log.Printf("[TIER 4 ENGAGED] Admission control ACTIVE (limit: %d in-flight)", s.maxEmergencyQueue.Load())
	} else if wasActive && !enable {
		log.Println("[TIER 4 DISENGAGED] Admission control DEACTIVATED")
	}
}

func (s *LoadShedder) IsActive() bool {
	return s.active.Load()
}

func (s *LoadShedder) GetStats() (int64, int64, int64) {
	return s.inFlight.Load(), s.passedCount.Load(), s.rejectedCount.Load()
}

// SnapshotWindow returns the edge statistics since the previous call and
// starts a new window.
func (s *LoadShedder) SnapshotWindow() telemetry.EdgeStats {
	s.winMu.Lock()
	now := time.Now()
	dt := now.Sub(s.winStart).Seconds()
	if dt <= 0 {
		dt = 1e-3
	}
	lat := s.winLat
	st := telemetry.EdgeStats{
		WindowSec:    dt,
		ArrivalRate:  float64(s.winArrived) / dt,
		AdmittedRate: float64(s.winAdmitted) / dt,
		SuccessRate:  float64(s.winSuccess) / dt,
		RejectedRate: float64(s.winRejected) / dt,
	}
	s.winStart = now
	s.winArrived, s.winAdmitted, s.winRejected, s.winSuccess, s.winSeen = 0, 0, 0, 0, 0
	s.winLat = make([]float64, 0, 256)
	s.winMu.Unlock()

	if len(lat) > 0 {
		sort.Float64s(lat)
		st.P50 = time.Duration(quantile(lat, 0.50) * float64(time.Millisecond))
		st.P95 = time.Duration(quantile(lat, 0.95) * float64(time.Millisecond))
	}
	st.SamplesInP95 = len(lat)
	st.InFlight = s.inFlight.Load()
	if s.active.Load() {
		st.AdmissionCap = s.maxEmergencyQueue.Load()
	}
	return st
}

func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(q*float64(len(sorted))+0.5) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *LoadShedder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Internal health check for Kubernetes liveness/readiness
	if r.URL.Path == "/healthz" {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK\n"))
		return
	}
	// Internal status endpoint
	if r.URL.Path == "/orchestrator/status" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"running","tier4_active":` + boolToString(s.active.Load()) + `}`))
		return
	}

	s.winMu.Lock()
	s.winArrived++
	s.winMu.Unlock()

	// Always track real concurrent in-flight requests
	current := s.inFlight.Add(1)
	defer s.inFlight.Add(-1)

	// Tier 4: fast 429 when the admission limit is exceeded
	if s.active.Load() && current > s.maxEmergencyQueue.Load() {
		s.rejectedCount.Add(1)
		metrics.RequestsRejectedTotal.Inc()
		s.winMu.Lock()
		s.winRejected++
		s.winMu.Unlock()
		w.Header().Set("Retry-After", "2")
		w.Header().Set("X-Mitigation-Tier", "Tier-4-Emergency-Load-Shedding")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"cluster_capacity_exhausted_please_retry_later"}`))
		return
	}

	s.passedCount.Add(1)
	metrics.RequestsPassedTotal.Inc()
	s.winMu.Lock()
	s.winAdmitted++
	s.winMu.Unlock()

	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	t0 := time.Now()
	s.proxy.ServeHTTP(rec, r)
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	metrics.ProxyLatency.Observe(ms / 1000.0)

	s.winMu.Lock()
	if rec.status >= 200 && rec.status < 300 {
		s.winSuccess++
	}
	s.winSeen++
	if len(s.winLat) < maxLatencySamples {
		s.winLat = append(s.winLat, ms)
	} else if j := fastRand(s.winSeen); j < maxLatencySamples {
		s.winLat[j] = ms // reservoir sampling keeps the sample unbiased
	}
	s.winMu.Unlock()
}

var randState atomic.Uint64

func fastRand(n int64) int64 {
	// xorshift; good enough for reservoir sampling
	x := randState.Add(0x9E3779B97F4A7C15)
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	return int64((x * 2685821657736338717) % uint64(n))
}

func boolToString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
