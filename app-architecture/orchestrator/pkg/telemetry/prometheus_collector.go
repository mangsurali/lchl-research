package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type PrometheusCollector struct {
	baseURL    string
	httpClient *http.Client
}

type promQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []interface{}     `json:"value"` // [timestamp, "string_value"]
		} `json:"result"`
	} `json:"data"`
}

func NewPrometheusCollector(baseURL string) *PrometheusCollector {
	return &PrometheusCollector{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 4 * time.Second,
		},
	}
}

func (p *PrometheusCollector) QueryScalar(ctx context.Context, query string) (float64, error) {
	reqURL := fmt.Sprintf("%s/api/v1/query?query=%s", p.baseURL, url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return 0, err
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("prometheus returned status code %d", resp.StatusCode)
	}

	var res promQueryResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return 0, err
	}

	if len(res.Data.Result) == 0 || len(res.Data.Result[0].Value) < 2 {
		return 0, nil // no data
	}

	valStr, ok := res.Data.Result[0].Value[1].(string)
	if !ok {
		return 0, nil
	}

	val, err := strconv.ParseFloat(valStr, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, nil
	}

	return val, nil
}

// CollectIngressP95 queries p95 latency in milliseconds
func (p *PrometheusCollector) CollectIngressP95(ctx context.Context) (time.Duration, error) {
	// Query Linkerd inbound latency in benchmark-env
	query := `histogram_quantile(0.95, sum(rate(response_latency_ms_bucket{direction="inbound",namespace="benchmark-env"}[30s])) by (le))`
	val, err := p.QueryScalar(ctx, query)
	if err != nil || val <= 0 {
		// Fallback query for app-backend http_request_duration_seconds
		queryFallback := `histogram_quantile(0.95, sum(rate(http_request_duration_seconds_bucket{namespace="benchmark-env"}[30s])) by (le)) * 1000`
		val, err = p.QueryScalar(ctx, queryFallback)
	}

	if err != nil {
		return 0, err
	}
	return time.Duration(val * float64(time.Millisecond)), nil
}

// CollectServiceMetrics retrieves latency and CPU for named service
func (p *PrometheusCollector) CollectServiceMetrics(ctx context.Context, namespace, serviceName string) (time.Duration, int64, error) {
	// Latency p95: match container name and namespace
	latencyQuery := fmt.Sprintf(`histogram_quantile(0.95, sum(rate(http_request_duration_seconds_bucket{container="%s",namespace="%s"}[30s])) by (le)) * 1000`, serviceName, namespace)
	latMs, err := p.QueryScalar(ctx, latencyQuery)
	if err != nil || latMs <= 0 {
		// Fallback to Linkerd latency for this pod prefix
		linkerdQuery := fmt.Sprintf(`histogram_quantile(0.95, sum(rate(response_latency_ms_bucket{direction="inbound",namespace="%s",pod=~"%s-.*"}[30s])) by (le))`, namespace, serviceName)
		latMs, _ = p.QueryScalar(ctx, linkerdQuery)
	}

	// CPU millicores: match container
	cpuQuery := fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{namespace="%s",container="%s"}[30s])) * 1000`, namespace, serviceName)
	cpuMilli, _ := p.QueryScalar(ctx, cpuQuery)
	if cpuMilli <= 0 {
		cpuPodQuery := fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{namespace="%s",pod=~"%s-.*",container!="",container!="POD",container!="linkerd-proxy"}[30s])) * 1000`, namespace, serviceName)
		cpuMilli, _ = p.QueryScalar(ctx, cpuPodQuery)
	}

	return time.Duration(latMs * float64(time.Millisecond)), int64(cpuMilli), nil
}

// CollectPostgresMetrics queries PostgreSQL lock wait and CPU
func (p *PrometheusCollector) CollectPostgresMetrics(ctx context.Context, namespace string) (float64, int64, error) {
	cpuQuery := fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{namespace="%s",container="postgres"}[30s])) * 100`, namespace)
	cpuPct, _ := p.QueryScalar(ctx, cpuQuery)
	if cpuPct <= 0 {
		cpuPodQuery := fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{namespace="%s",pod=~"postgres-.*",container!="",container!="POD",container!="linkerd-proxy"}[30s])) * 100`, namespace)
		cpuPct, _ = p.QueryScalar(ctx, cpuPodQuery)
	}

	lockQuery := fmt.Sprintf(`sum(pg_stat_activity_count{namespace="%s",wait_event_type="Lock"}) or vector(0)`, namespace)
	locks, _ := p.QueryScalar(ctx, lockQuery)

	return cpuPct, int64(locks), nil
}
