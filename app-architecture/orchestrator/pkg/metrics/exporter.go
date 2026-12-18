package metrics

import (
	"fmt"
	"log"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	TierActive = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "orchestrator_escalation_tier_active",
			Help: "Current active state of each escalation tier (1=Active, 0=Inactive)",
		},
		[]string{"tier", "description"},
	)

	PgBouncerCurrentPoolSize = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "orchestrator_pgbouncer_current_pool_size",
			Help: "Current dynamic pool size tuned for PgBouncer",
		},
	)

	RedisStreamBacklog = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "orchestrator_redis_stream_backlog",
			Help: "Current observed Redis stream order backlog",
		},
	)

	LoadSheddingActive = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "orchestrator_load_shedding_active",
			Help: "1 if Tier 4 protective load shedding is currently active, 0 otherwise",
		},
	)

	RequestsRejectedTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "orchestrator_requests_rejected_total",
			Help: "Total requests fast-dropped with HTTP 429 by Tier 4 Load Shedder",
		},
	)

	AdmissionLimit = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "orchestrator_admission_limit",
			Help: "Current Tier 4 admission limit (max in-flight requests)",
		},
	)

	ProxyLatency = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "orchestrator_proxy_request_duration_seconds",
			Help:    "Latency of admitted requests measured at the orchestrator proxy",
			Buckets: []float64{.01, .025, .05, .1, .25, .5, .75, 1, 1.5, 2, 3, 5, 8, 13},
		},
	)

	LayerPressure = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "orchestrator_layer_pressure",
			Help: "Normalised pressure x/theta per layer (>1 means threshold violated)",
		},
		[]string{"layer"},
	)

	Bottleneck = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "orchestrator_bottleneck",
			Help: "1 for the layer currently identified as the bottleneck",
		},
		[]string{"layer"},
	)

	ActionsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "orchestrator_actions_total",
			Help: "Control actions executed, by tier and action",
		},
		[]string{"tier", "action"},
	)

	RequestsPassedTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "orchestrator_requests_passed_total",
			Help: "Total requests successfully proxied by admission gate",
		},
	)
)

func StartMetricsServer(port int) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())

	addr := fmt.Sprintf(":%d", port)
	log.Printf("[METRICS] Exporter listening on %s/metrics", addr)

	go func() {
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Fatalf("[ERROR] Metrics server failed: %v", err)
		}
	}()
}
