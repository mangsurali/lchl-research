package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/benchmark/backend/internal/middleware"
)

type PingHandler struct{}

func NewPingHandler() *PingHandler {
	return &PingHandler{}
}

func (h *PingHandler) Ping(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserClaims(r.Context())

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"message":     "pong",
		"user_id":     claims.UserID,
		"username":    claims.Username,
		"roles":       claims.Roles,
		"server_time": time.Now().UTC().Format(time.RFC3339Nano),
	})
}
