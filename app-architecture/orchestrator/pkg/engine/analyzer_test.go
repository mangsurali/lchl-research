package engine

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/benchmark/orchestrator/pkg/actuators"
	"github.com/benchmark/orchestrator/pkg/config"
	"github.com/benchmark/orchestrator/pkg/telemetry"
	apps "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func setupTestEngine() (*OrchestrationEngine, *telemetry.ClusterTelemetryState, *fake.Clientset) {
	fakeClient := fake.NewSimpleClientset()

	// Seed deployments in fake client
	for _, name := range []string{"app-worker", "app-backend", "app-frontend"} {
		dep := &apps.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "benchmark-env",
			},
			Spec: apps.DeploymentSpec{
				Replicas: int32Ptr(2),
			},
		}
		_, _ = fakeClient.AppsV1().Deployments("benchmark-env").Create(context.Background(), dep, metav1.CreateOptions{})
	}

	cfg := config.Config{
		Namespace:                  "benchmark-env",
		TargetP99RTT:               300 * time.Millisecond,
		ServiceLatencyThreshold:    250 * time.Millisecond,
		ServiceCPUThreshold:        400,
		WorkerBacklogThreshold:     5000,
		WorkerGrowthThreshold:      20.0,
		PgBouncerWaitingThreshold:  10,
		PgBouncerWaitTimeThreshold: 50.0,
		PostgresCPUThreshold:       80.0,
		PostgresIOStallThreshold:   1.5,
		ScaleDownCooldown:          1 * time.Second,
		TuningCooldown:             1 * time.Second,
		VerticalScaleCooldown:      1 * time.Second,
	}

	state := telemetry.NewClusterTelemetryState()
	state.Services["app-worker"] = &telemetry.ServiceMetrics{CurrentReplicas: 2}
	state.Services["app-backend"] = &telemetry.ServiceMetrics{CurrentReplicas: 2}
	state.Services["app-frontend"] = &telemetry.ServiceMetrics{CurrentReplicas: 2}
	state.PgBouncer.ActivePoolSize = 25

	targetURL, _ := url.Parse("http://localhost:8080")
	hScaler := actuators.NewHorizontalScaler(fakeClient, "benchmark-env")
	vScaler := actuators.NewVerticalScaler(fakeClient, "benchmark-env")
	pgbTuner := actuators.NewPgBouncerTuner("mock-dsn")
	loadShedder := actuators.NewLoadShedder(targetURL, 50)

	engine := NewOrchestrationEngine(cfg, state, hScaler, vScaler, pgbTuner, loadShedder)
	return engine, state, fakeClient
}

func int32Ptr(i int32) *int32 {
	return &i
}

func TestTier1WorkerScaling(t *testing.T) {
	engine, state, fakeClient := setupTestEngine()
	ctx := context.Background()

	// Simulate high Redis backlog and growth
	state.Lock()
	state.RedisBacklog = 8000
	state.RedisGrowth = 35.0
	state.Unlock()

	engine.EvaluateAndMitigate(ctx)

	// Verify worker was scaled out
	dep, err := fakeClient.AppsV1().Deployments("benchmark-env").Get(ctx, "app-worker", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("Failed to get app-worker deployment: %v", err)
	}

	if dep.Spec.Replicas == nil || *dep.Spec.Replicas <= 2 {
		t.Errorf("Expected app-worker replicas > 2, got %v", dep.Spec.Replicas)
	}
}

func TestTier1BackendScaling(t *testing.T) {
	engine, state, fakeClient := setupTestEngine()
	ctx := context.Background()

	// Simulate high in-mesh latency
	state.Lock()
	state.Services["app-backend"].InMeshLatencyP95 = 350 * time.Millisecond
	state.Unlock()

	engine.EvaluateAndMitigate(ctx)

	dep, err := fakeClient.AppsV1().Deployments("benchmark-env").Get(ctx, "app-backend", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("Failed to get app-backend deployment: %v", err)
	}

	if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 4 {
		t.Errorf("Expected app-backend replicas to scale from 2 to 4, got %v", dep.Spec.Replicas)
	}
}

func TestTier4ProtectiveLoadShedding(t *testing.T) {
	engine, state, _ := setupTestEngine()
	ctx := context.Background()

	// Condition 1: High Ingress RTT but tiers NOT maxed out -> Shedding should NOT be active
	state.Lock()
	state.IngressP95 = 500 * time.Millisecond
	state.Services["app-backend"].MaxReplicasReached = false
	state.Unlock()

	engine.EvaluateAndMitigate(ctx)
	if state.GetSnapshot().IsShedding {
		t.Errorf("Tier 4 shedding should not activate before all capacities are maxed")
	}

	// Condition 2: High Ingress RTT AND all tiers maxed out -> Shedding MUST be active
	state.Lock()
	state.Services["app-backend"].MaxReplicasReached = true
	state.Services["app-worker"].MaxReplicasReached = true
	state.Services["app-frontend"].MaxReplicasReached = true
	state.PgBouncer.ActivePoolSize = 150 // max pool cap reached
	state.Postgres.MaxVerticalHit = true // max vertical limit reached
	state.Unlock()

	engine.EvaluateAndMitigate(ctx)
	if !state.GetSnapshot().IsShedding {
		t.Errorf("Tier 4 shedding MUST activate when SLO is breached and all tiers are maxed")
	}

	// Condition 3: Ingress recovers below SLO -> Shedding MUST disengage
	state.Lock()
	state.IngressP95 = 150 * time.Millisecond
	state.Unlock()

	engine.EvaluateAndMitigate(ctx)
	if state.GetSnapshot().IsShedding {
		t.Errorf("Tier 4 shedding should disengage when Ingress RTT recovers below SLO")
	}
}
