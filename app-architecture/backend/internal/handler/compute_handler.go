package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/benchmark/backend/internal/domain"
	"github.com/benchmark/backend/internal/service"
)

type ComputeHandler struct {
	computeService *service.ComputeService
}

func NewComputeHandler(computeService *service.ComputeService) *ComputeHandler {
	return &ComputeHandler{computeService: computeService}
}

func (h *ComputeHandler) HashVerify(w http.ResponseWriter, r *http.Request) {
	iterations := 2000
	if iterStr := r.URL.Query().Get("iterations"); iterStr != "" {
		if i, err := strconv.Atoi(iterStr); err == nil && i > 0 {
			iterations = i
		}
	}

	var payload string
	if r.Body != nil {
		var req domain.ComputeHashRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
			if req.Iterations > 0 {
				iterations = req.Iterations
			}
			payload = req.Payload
		}
	}

	result, err := h.computeService.ExecuteHashVerify(r.Context(), iterations, payload)
	if err != nil {
		http.Error(w, `{"error": "compute error"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(result)
}
