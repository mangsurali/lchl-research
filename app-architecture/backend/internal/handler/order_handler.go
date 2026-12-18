package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/benchmark/backend/internal/domain"
	"github.com/benchmark/backend/internal/middleware"
	"github.com/benchmark/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

type OrderHandler struct {
	orderService *service.OrderService
}

func NewOrderHandler(orderService *service.OrderService) *OrderHandler {
	return &OrderHandler{orderService: orderService}
}

// POST /api/v1/orders (Standard Transactional Create Order)
func (h *OrderHandler) CreateOrderStandard(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserClaims(r.Context())

	var req domain.CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "malformed request payload"}`, http.StatusBadRequest)
		return
	}

	resp, err := h.orderService.CreateOrderStandard(r.Context(), claims.UserID, &req)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

// POST /api/v1/orders/sync (High Lock Contention Order with Row Locking)
func (h *OrderHandler) CreateOrderSync(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserClaims(r.Context())

	var req domain.CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "malformed request payload"}`, http.StatusBadRequest)
		return
	}

	resp, err := h.orderService.CreateOrderSyncWithLock(r.Context(), claims.UserID, &req)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

// POST /api/v1/orders/async (Asynchronous Buffered Order)
func (h *OrderHandler) CreateOrderAsync(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserClaims(r.Context())

	var req domain.CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "malformed request payload"}`, http.StatusBadRequest)
		return
	}

	resp, err := h.orderService.CreateOrderAsync(r.Context(), claims.UserID, &req)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(resp)
}

// GET /api/v1/orders/my-history
func (h *OrderHandler) GetMyHistory(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserClaims(r.Context())

	limitStr := r.URL.Query().Get("limit")
	limit := 10
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 50 {
		limit = l
	}

	orders, err := h.orderService.GetOrderHistory(r.Context(), claims.UserID, limit)
	if err != nil {
		http.Error(w, `{"error": "failed to retrieve order history"}`, http.StatusInternalServerError)
		return
	}

	if orders == nil {
		orders = []domain.Order{}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(orders)
}

// GET /api/v1/orders/status/{uuid}
func (h *OrderHandler) GetOrderStatus(w http.ResponseWriter, r *http.Request) {
	orderUUID := chi.URLParam(r, "uuid")
	if orderUUID == "" {
		http.Error(w, `{"error": "missing order uuid"}`, http.StatusBadRequest)
		return
	}

	status, err := h.orderService.GetOrderStatus(r.Context(), orderUUID)
	if err != nil {
		http.Error(w, `{"error": "order status not found"}`, http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(status)
}
