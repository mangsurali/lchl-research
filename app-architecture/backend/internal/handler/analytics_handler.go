package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/benchmark/backend/internal/service"
)

type AnalyticsHandler struct {
	analyticsService *service.AnalyticsService
}

func NewAnalyticsHandler(analyticsService *service.AnalyticsService) *AnalyticsHandler {
	return &AnalyticsHandler{analyticsService: analyticsService}
}

func (h *AnalyticsHandler) GetReports(w http.ResponseWriter, r *http.Request) {
	bypassCacheStr := r.URL.Query().Get("bypass_cache")
	bypassCache := bypassCacheStr == "true" || r.Header.Get("X-Cache-Bypass") == "true"

	daysStr := r.URL.Query().Get("days")
	days := 7
	if d, err := strconv.Atoi(daysStr); err == nil && d > 0 && d <= 90 {
		days = d
	}

	report, err := h.analyticsService.GetReport(r.Context(), bypassCache, days)
	if err != nil {
		http.Error(w, `{"error": "failed to generate analytics report"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Cache", report.CacheStatus)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(report)
}
