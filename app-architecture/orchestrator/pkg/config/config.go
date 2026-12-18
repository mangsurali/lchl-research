package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Namespace                  string
	PrometheusURL              string
	TargetBackendURL           string
	RedisAddr                  string
	PgBouncerAdminDSN          string
	TargetP99RTT               time.Duration
	PollInterval               time.Duration
	ListenPort                 int
	MetricsPort                int
	MaxEmergencyQueue          int64
	ScaleDownCooldown          time.Duration
	TuningCooldown             time.Duration
	VerticalScaleCooldown      time.Duration
	WorkerBacklogThreshold     int64
	WorkerGrowthThreshold      float64
	ServiceLatencyThreshold    time.Duration
	ServiceCPUThreshold        int64
	PgBouncerWaitingThreshold  int64
	PgBouncerWaitTimeThreshold float64
	PostgresCPUThreshold       float64
	PostgresIOStallThreshold   float64
	PostgresLockThreshold      int64

	// ---- v3 (tiered escalation) settings -------------------------------
	// Mode: "tiered" (bottleneck-aware escalation, default), "parallel"
	// (legacy v10-v13 behaviour, kept for reproducibility) or "passthrough"
	// (proxy only, no control action; used as the fair static baseline so
	// that every configuration has the same network path).
	Mode string
	// Ablation switches. A disabled tier is treated as having zero capacity.
	EnableTier1 bool
	EnableTier2 bool
	EnableTier3 bool
	EnableTier4 bool
	// Tier3Mode: "inplace" (pods/resize subresource, K8s >= 1.33),
	// "restart" (patch StatefulSet template -> pod restart, legacy) or "disabled".
	Tier3Mode string
	// SLO on client-visible latency of admitted requests (used for pEdge and goodput).
	SLOLatency time.Duration
	// Target latency used by the Little's-law admission limit (C = X * L_target).
	AdmissionTargetLatency time.Duration
	AdmissionMinLimit      int64
	AdmissionMaxGrowth     float64
	// Headroom factor epsilon in P = ceil(lambda * W * (1+epsilon)).
	PoolHeadroom float64
	// Hysteresis.
	EngageCycles  int
	ReleaseCycles int
	ReleaseRatio  float64
	// Time given to a capacity action to take effect before Tier 4 may engage.
	ActuationGrace time.Duration
	// Upper bound of backend replicas (Tier 1 capacity).
	BackendMaxReplicas int32
	// PgBouncer database whose pools/stats are inspected ("" = all except pgbouncer).
	PgBouncerDatabase string
}

func LoadConfig() Config {
	targetP99Ms := getEnvFloat("TARGET_P99_RTT_MS", 300.0)
	pollSec := getEnvInt("POLL_INTERVAL_SEC", 2)
	scaleDownCooldownSec := getEnvInt("SCALE_DOWN_COOLDOWN_SEC", 60)
	tuningCooldownSec := getEnvInt("TUNING_COOLDOWN_SEC", 10)
	verticalCooldownSec := getEnvInt("VERTICAL_SCALE_COOLDOWN_SEC", 120)
	svcLatencyMs := getEnvFloat("SERVICE_LATENCY_THRESHOLD_MS", 250.0)

	return Config{
		Namespace:                  getEnv("K8S_NAMESPACE", "benchmark-env"),
		PrometheusURL:              getEnv("PROMETHEUS_URL", "http://monitoring-kube-prometheus-prometheus.monitoring.svc.cluster.local:9090"),
		TargetBackendURL:           getEnv("TARGET_BACKEND_URL", "http://app-backend.benchmark-env.svc.cluster.local:8080"),
		RedisAddr:                  getEnv("REDIS_ADDR", "redis.benchmark-env.svc.cluster.local:6379"),
		PgBouncerAdminDSN:          getEnv("PGBOUNCER_ADMIN_DSN", "postgres://postgres:postgres@pgbouncer.benchmark-env.svc.cluster.local:6432/pgbouncer?sslmode=disable"),
		TargetP99RTT:               time.Duration(targetP99Ms * float64(time.Millisecond)),
		PollInterval:               time.Duration(pollSec) * time.Second,
		ListenPort:                 getEnvInt("PORT", 8080),
		MetricsPort:                getEnvInt("METRICS_PORT", 9090),
		MaxEmergencyQueue:          int64(getEnvInt("MAX_EMERGENCY_QUEUE", 35)),
		ScaleDownCooldown:          time.Duration(scaleDownCooldownSec) * time.Second,
		TuningCooldown:             time.Duration(tuningCooldownSec) * time.Second,
		VerticalScaleCooldown:      time.Duration(verticalCooldownSec) * time.Second,
		WorkerBacklogThreshold:     int64(getEnvInt("WORKER_BACKLOG_THRESHOLD", 5000)),
		WorkerGrowthThreshold:      getEnvFloat("WORKER_GROWTH_THRESHOLD", 20.0),
		ServiceLatencyThreshold:    time.Duration(svcLatencyMs * float64(time.Millisecond)),
		ServiceCPUThreshold:        int64(getEnvInt("SERVICE_CPU_THRESHOLD_MILLICORES", 400)),
		PgBouncerWaitingThreshold:  int64(getEnvInt("PGBOUNCER_WAITING_THRESHOLD", 5)),
		PgBouncerWaitTimeThreshold: getEnvFloat("PGBOUNCER_WAIT_TIME_MS_THRESHOLD", 30.0),
		PostgresCPUThreshold:       getEnvFloat("POSTGRES_CPU_THRESHOLD_PCT", 60.0),
		PostgresIOStallThreshold:   getEnvFloat("POSTGRES_IO_STALL_THRESHOLD_SEC", 1.5),
		PostgresLockThreshold:      int64(getEnvInt("POSTGRES_LOCK_THRESHOLD", 5)),

		Mode:                   strings.ToLower(getEnv("ORCH_MODE", "tiered")),
		EnableTier1:            getEnvBool("ENABLE_TIER1", true),
		EnableTier2:            getEnvBool("ENABLE_TIER2", true),
		EnableTier3:            getEnvBool("ENABLE_TIER3", true),
		EnableTier4:            getEnvBool("ENABLE_TIER4", true),
		Tier3Mode:              strings.ToLower(getEnv("TIER3_MODE", "inplace")),
		SLOLatency:             time.Duration(getEnvFloat("SLO_LATENCY_MS", 1000.0) * float64(time.Millisecond)),
		AdmissionTargetLatency: time.Duration(getEnvFloat("ADMISSION_TARGET_LATENCY_MS", 500.0) * float64(time.Millisecond)),
		AdmissionMinLimit:      int64(getEnvInt("ADMISSION_MIN_LIMIT", 20)),
		AdmissionMaxGrowth:     getEnvFloat("ADMISSION_MAX_GROWTH", 1.5),
		PoolHeadroom:           getEnvFloat("POOL_HEADROOM", 0.2),
		EngageCycles:           getEnvInt("ENGAGE_CYCLES", 2),
		ReleaseCycles:          getEnvInt("RELEASE_CYCLES", 3),
		ReleaseRatio:           getEnvFloat("RELEASE_RATIO", 0.7),
		ActuationGrace:         time.Duration(getEnvInt("ACTUATION_GRACE_SEC", 20)) * time.Second,
		BackendMaxReplicas:     int32(getEnvInt("BACKEND_MAX_REPLICAS", 8)),
		PgBouncerDatabase:      getEnv("PGBOUNCER_DATABASE", "app_db"),
	}
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return strings.TrimSpace(val)
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
			return i
		}
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if val := os.Getenv(key); val != "" {
		if b, err := strconv.ParseBool(strings.TrimSpace(val)); err == nil {
			return b
		}
	}
	return defaultVal
}

func getEnvFloat(key string, defaultVal float64) float64 {
	if val := os.Getenv(key); val != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
			return f
		}
	}
	return defaultVal
}
