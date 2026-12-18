package actuators

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestLoadShedderFastReject(t *testing.T) {
	// Mock backend server
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("backend success"))
	}))
	defer backend.Close()

	targetURL, _ := url.Parse(backend.URL)
	// Set queue limit to 0 so any active in-flight request when active is dropped
	shedder := NewLoadShedder(targetURL, 0)

	// 1. Normal state: inactive shedding -> requests should pass
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
	rec := httptest.NewRecorder()
	shedder.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK, got %d", rec.Code)
	}

	// 2. Health check route should always return 200
	reqHealth := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	recHealth := httptest.NewRecorder()
	shedder.ServeHTTP(recHealth, reqHealth)
	if recHealth.Code != http.StatusOK {
		t.Errorf("Expected /healthz to return 200, got %d", recHealth.Code)
	}

	// 3. Activate shedding -> should reject with 429
	shedder.EnableAdaptiveShedding(true)
	reqSpike := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
	recSpike := httptest.NewRecorder()
	shedder.ServeHTTP(recSpike, reqSpike)

	if recSpike.Code != http.StatusTooManyRequests {
		t.Errorf("Expected status 429 Too Many Requests, got %d", recSpike.Code)
	}

	if recSpike.Header().Get("Retry-After") != "2" {
		t.Errorf("Expected Retry-After header '2', got '%s'", recSpike.Header().Get("Retry-After"))
	}

	if recSpike.Header().Get("X-Mitigation-Tier") != "Tier-4-Emergency-Load-Shedding" {
		t.Errorf("Expected X-Mitigation-Tier header, got '%s'", recSpike.Header().Get("X-Mitigation-Tier"))
	}
}
