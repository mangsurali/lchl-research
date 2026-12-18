package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/homedir"
)

// Config holds runtime settings parsed from environment variables
type Config struct {
	TargetDeployment     string
	TargetNamespace      string
	BaseThresholdMs      float64
	StepSizeMs           float64
	MinReplicas          int
	MaxReplicas          int
	PollIntervalSec      int
	ScaleDownCooldownSec int
	MetricSource         string // "direct" or "prometheus"
	PrometheusURL        string
	PrometheusQuery      string
	BackendMetricsPort   int
	HealthPort           int
}

func loadConfig() Config {
	return Config{
		TargetDeployment:     getEnv("TARGET_DEPLOYMENT", "app-backend"),
		TargetNamespace:      getEnv("TARGET_NAMESPACE", "benchmark-env"),
		BaseThresholdMs:      getEnvFloat("BASE_THRESHOLD_MS", 1000.0),
		StepSizeMs:           getEnvFloat("STEP_SIZE_MS", 200.0),
		MinReplicas:          getEnvInt("MIN_REPLICAS", 2),
		MaxReplicas:          getEnvInt("MAX_REPLICAS", 8),
		PollIntervalSec:      getEnvInt("POLL_INTERVAL_SEC", 5),
		ScaleDownCooldownSec: getEnvInt("SCALE_DOWN_COOLDOWN_SEC", 60),
		MetricSource:         strings.ToLower(getEnv("METRIC_SOURCE", "direct")),
		PrometheusURL:        getEnv("PROMETHEUS_URL", "http://prometheus:9090"),
		PrometheusQuery:      getEnv("PROMETHEUS_QUERY", "sum(rate(http_request_duration_seconds_sum{app=\"app-backend\"}[1m])) / sum(rate(http_request_duration_seconds_count{app=\"app-backend\"}[1m])) * 1000"),
		BackendMetricsPort:   getEnvInt("BACKEND_METRICS_PORT", 8080),
		HealthPort:           getEnvInt("PORT", 9095),
	}
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return defaultVal
}

func getEnvFloat(key string, defaultVal float64) float64 {
	if val := os.Getenv(key); val != "" {
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			return f
		}
	}
	return defaultVal
}

// CalculateDesiredReplicas applies the step-ladder formula:
// If latency < BaseThresholdMs -> MinReplicas
// If latency >= BaseThresholdMs:
//
//	step = floor((latency - BaseThresholdMs) / StepSizeMs)
//	target = (MinReplicas + 1) + step
//	clamped between MinReplicas and MaxReplicas
func CalculateDesiredReplicas(latencyMs float64, baseThresholdMs float64, stepSizeMs float64, minReplicas int, maxReplicas int) int {
	if latencyMs < baseThresholdMs {
		return minReplicas
	}

	diff := latencyMs - baseThresholdMs
	steps := int(math.Floor(diff / stepSizeMs))
	target := (minReplicas + 1) + steps

	if target > maxReplicas {
		return maxReplicas
	}
	if target < minReplicas {
		return minReplicas
	}
	return target
}

type MetricsCollector struct {
	client     *kubernetes.Clientset
	config     Config
	httpClient *http.Client

	// For direct pod scraping state
	prevDurationSum   float64
	prevRequestCount  float64
	hasPreviousSample bool
	mu                sync.Mutex
}

func NewMetricsCollector(client *kubernetes.Clientset, cfg Config) *MetricsCollector {
	return &MetricsCollector{
		client: client,
		config: cfg,
		httpClient: &http.Client{
			Timeout: 4 * time.Second,
		},
	}
}

// GetCurrentLatency retrieves latency in milliseconds based on configured MetricSource
func (mc *MetricsCollector) GetCurrentLatency(ctx context.Context) (float64, error) {
	if mc.config.MetricSource == "prometheus" {
		return mc.getLatencyFromPrometheus(ctx)
	}
	return mc.getLatencyFromDirectScrape(ctx)
}

type promQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []interface{}     `json:"value"` // [timestamp, "value_string"]
		} `json:"result"`
	} `json:"data"`
}

func (mc *MetricsCollector) getLatencyFromPrometheus(ctx context.Context) (float64, error) {
	queryURL := fmt.Sprintf("%s/api/v1/query?query=%s", mc.config.PrometheusURL, url.QueryEscape(mc.config.PrometheusQuery))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, queryURL, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create prometheus request: %w", err)
	}

	resp, err := mc.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("prometheus query failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("prometheus returned status code %d", resp.StatusCode)
	}

	var res promQueryResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return 0, fmt.Errorf("failed to decode prometheus json: %w", err)
	}

	if len(res.Data.Result) == 0 || len(res.Data.Result[0].Value) < 2 {
		// Empty result vector (no active traffic) -> 0ms latency
		return 0.0, nil
	}

	valStr, ok := res.Data.Result[0].Value[1].(string)
	if !ok {
		return 0.0, nil
	}

	latency, err := strconv.ParseFloat(valStr, 64)
	if err != nil || math.IsNaN(latency) || math.IsInf(latency, 0) {
		return 0.0, nil
	}

	return latency, nil
}

// getLatencyFromDirectScrape scrapes /metrics on each backend Pod IP
func (mc *MetricsCollector) getLatencyFromDirectScrape(ctx context.Context) (float64, error) {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	pods, err := mc.client.CoreV1().Pods(mc.config.TargetNamespace).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("app=%s", mc.config.TargetDeployment),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to list backend pods: %w", err)
	}

	var totalDurationSum float64
	var totalRequestCount float64
	scrapedPods := 0

	for _, pod := range pods.Items {
		if pod.Status.Phase != corev1.PodRunning || pod.Status.PodIP == "" {
			continue
		}

		metricsURL := fmt.Sprintf("http://%s:%d/metrics", pod.Status.PodIP, mc.config.BackendMetricsPort)
		durSum, reqCount, err := mc.scrapePodMetrics(ctx, metricsURL)
		if err != nil {
			// Pod might be initializing, skip
			continue
		}

		totalDurationSum += durSum
		totalRequestCount += reqCount
		scrapedPods++
	}

	if scrapedPods == 0 {
		return 0.0, fmt.Errorf("no running pods with accessible /metrics found")
	}

	if !mc.hasPreviousSample {
		mc.prevDurationSum = totalDurationSum
		mc.prevRequestCount = totalRequestCount
		mc.hasPreviousSample = true
		// First sample: establish baseline
		return 0.0, nil
	}

	deltaRequests := totalRequestCount - mc.prevRequestCount
	deltaDuration := totalDurationSum - mc.prevDurationSum

	// Update previous counters
	mc.prevDurationSum = totalDurationSum
	mc.prevRequestCount = totalRequestCount

	if deltaRequests <= 0 || deltaDuration < 0 {
		// No new requests processed during interval
		return 0.0, nil
	}

	// Calculate average latency in milliseconds
	avgLatencySeconds := deltaDuration / deltaRequests
	avgLatencyMs := avgLatencySeconds * 1000.0

	return avgLatencyMs, nil
}

func (mc *MetricsCollector) scrapePodMetrics(ctx context.Context, url string) (float64, float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, 0, err
	}

	resp, err := mc.httpClient.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("pod returned %d", resp.StatusCode)
	}

	var durationSum float64
	var requestCount float64

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}

		// Look for http_request_duration_seconds_sum and http_request_duration_seconds_count
		if strings.HasPrefix(line, "http_request_duration_seconds_sum") {
			val := extractMetricValue(line)
			durationSum += val
		} else if strings.HasPrefix(line, "http_request_duration_seconds_count") {
			val := extractMetricValue(line)
			requestCount += val
		}
	}

	return durationSum, requestCount, scanner.Err()
}

func extractMetricValue(line string) float64 {
	parts := strings.Fields(line)
	if len(parts) >= 2 {
		val, err := strconv.ParseFloat(parts[len(parts)-1], 64)
		if err == nil {
			return val
		}
	}
	return 0.0
}

func main() {
	cfg := loadConfig()
	log.Printf("[INIT] Latency Autoscaler Controller starting...")
	log.Printf("[CONFIG] Target: %s/%s | Min: %d | Max: %d | Base: %.1fms | Step: %.1fms | Cooldown: %ds | Source: %s",
		cfg.TargetNamespace, cfg.TargetDeployment, cfg.MinReplicas, cfg.MaxReplicas,
		cfg.BaseThresholdMs, cfg.StepSizeMs, cfg.ScaleDownCooldownSec, cfg.MetricSource)

	// Start health endpoint in background
	go func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "OK\n")
		})
		addr := fmt.Sprintf(":%d", cfg.HealthPort)
		log.Printf("[HEALTH] Server listening on %s/healthz", addr)
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Fatalf("[ERROR] Health server failed: %v", err)
		}
	}()

	// Build Kubernetes client
	k8sConfig, err := rest.InClusterConfig()
	if err != nil {
		// Out-of-cluster fallback (e.g. local kubeconfig)
		kubeconfig := os.Getenv("KUBECONFIG")
		if kubeconfig == "" {
			if home := homedir.HomeDir(); home != "" {
				kubeconfig = filepath.Join(home, ".kube", "config")
			}
		}
		k8sConfig, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			log.Fatalf("[FATAL] Unable to build Kubernetes client config: %v", err)
		}
		log.Printf("[K8S] Using local kubeconfig: %s", kubeconfig)
	} else {
		log.Printf("[K8S] Running inside Kubernetes cluster using in-cluster ServiceAccount")
	}

	clientset, err := kubernetes.NewForConfig(k8sConfig)
	if err != nil {
		log.Fatalf("[FATAL] Failed to create Kubernetes clientset: %v", err)
	}

	collector := NewMetricsCollector(clientset, cfg)

	ticker := time.NewTicker(time.Duration(cfg.PollIntervalSec) * time.Second)
	defer ticker.Stop()

	var lastScaleTime time.Time
	scaleDownCooldown := time.Duration(cfg.ScaleDownCooldownSec) * time.Second

	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)

		// 1. Fetch Current Latency
		latencyMs, err := collector.GetCurrentLatency(ctx)
		if err != nil {
			log.Printf("[WARN] Failed to collect latency metrics: %v", err)
			cancel()
			continue
		}

		// 2. Fetch Current Deployment Scale
		scale, err := clientset.AppsV1().Deployments(cfg.TargetNamespace).GetScale(ctx, cfg.TargetDeployment, metav1.GetOptions{})
		if err != nil {
			log.Printf("[ERROR] Failed to get deployment scale for %s: %v", cfg.TargetDeployment, err)
			cancel()
			continue
		}

		currentReplicas := int(scale.Spec.Replicas)

		// 3. Calculate Desired Replicas based on step-ladder formula
		desiredReplicas := CalculateDesiredReplicas(
			latencyMs,
			cfg.BaseThresholdMs,
			cfg.StepSizeMs,
			cfg.MinReplicas,
			cfg.MaxReplicas,
		)

		now := time.Now()

		if desiredReplicas > currentReplicas {
			// SCALE-UP: Immediate action without cooldown
			step := int(math.Floor((latencyMs - cfg.BaseThresholdMs) / cfg.StepSizeMs))
			log.Printf("[SCALE-UP TRIGGERED] Latency: %.2fms >= %.1fms threshold | Step: %d (+%.0fms) | Scaling %s: %d -> %d pods",
				latencyMs, cfg.BaseThresholdMs, step, float64(step)*cfg.StepSizeMs, cfg.TargetDeployment, currentReplicas, desiredReplicas)

			scale.Spec.Replicas = int32(desiredReplicas)
			_, err = clientset.AppsV1().Deployments(cfg.TargetNamespace).UpdateScale(ctx, cfg.TargetDeployment, scale, metav1.UpdateOptions{})
			if err != nil {
				log.Printf("[ERROR] Failed to scale up deployment: %v", err)
			} else {
				lastScaleTime = now
				log.Printf("[SCALE-UP SUCCESS] Deployment %s scaled up to %d replicas", cfg.TargetDeployment, desiredReplicas)
			}

		} else if desiredReplicas < currentReplicas {
			// SCALE-DOWN: Enforce cooldown stabilization window
			timeSinceLastScale := now.Sub(lastScaleTime)
			if timeSinceLastScale < scaleDownCooldown {
				remaining := scaleDownCooldown - timeSinceLastScale
				log.Printf("[STABILIZING] Latency: %.2fms (<%.1fms threshold). Desired: %d, Current: %d. Holding replicas (cooldown active, %ds remaining)",
					latencyMs, cfg.BaseThresholdMs, desiredReplicas, currentReplicas, int(remaining.Seconds()))
			} else {
				log.Printf("[SCALE-DOWN TRIGGERED] Cooldown expired (%ds). Latency: %.2fms. Scaling %s: %d -> %d pods",
					cfg.ScaleDownCooldownSec, latencyMs, cfg.TargetDeployment, currentReplicas, desiredReplicas)

				scale.Spec.Replicas = int32(desiredReplicas)
				_, err = clientset.AppsV1().Deployments(cfg.TargetNamespace).UpdateScale(ctx, cfg.TargetDeployment, scale, metav1.UpdateOptions{})
				if err != nil {
					log.Printf("[ERROR] Failed to scale down deployment: %v", err)
				} else {
					lastScaleTime = now
					log.Printf("[SCALE-DOWN SUCCESS] Deployment %s scaled down to %d replicas", cfg.TargetDeployment, desiredReplicas)
				}
			}

		} else {
			// STEADY STATE
			if latencyMs >= cfg.BaseThresholdMs {
				log.Printf("[STEADY UNDER LOAD] Latency: %.2fms. Replicas: %d (at target capacity)", latencyMs, currentReplicas)
			} else {
				log.Printf("[STEADY NORMAL] Latency: %.2fms. Replicas: %d (nominal baseline)", latencyMs, currentReplicas)
			}
		}

		cancel()
	}
}

// Ensure autoscalingv1 is imported for scale subresource
var _ autoscalingv1.Scale
