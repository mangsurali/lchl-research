package handler

import (
	"net/http"

	"github.com/benchmark/backend/internal/middleware"
	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type RouterParams struct {
	HealthHandler    *HealthHandler
	PingHandler      *PingHandler
	ProductHandler   *ProductHandler
	OrderHandler     *OrderHandler
	AnalyticsHandler *AnalyticsHandler
	ComputeHandler   *ComputeHandler
	AuthMiddleware   *middleware.AuthMiddleware
}

func SetupRoutes(p RouterParams) http.Handler {
	r := chi.NewRouter()

	// Global Middlewares
	r.Use(chiMiddleware.Recoverer)
	r.Use(middleware.Cors())
	r.Use(middleware.ServerTiming)
	r.Use(middleware.PrometheusMetrics)

	// Ultra-Light: Baseline network & kernel overhead check
	r.Get("/healthz", p.HealthHandler.Healthz)

	// Prometheus metrics
	r.Handle("/metrics", promhttp.Handler())

	// API v1 Subrouter
	r.Route("/api/v1", func(api chi.Router) {
		// Medium: Products lookup (Redis Cache + DB Fallback)
		api.Get("/products/{id}", p.ProductHandler.GetProductByID)
		api.Get("/products", p.ProductHandler.ListProducts)

		// Heavy I/O: Analytics aggregation
		api.Get("/analytics/reports", p.AnalyticsHandler.GetReports)

		// Heavy CPU: Pure compute hashing & compression
		api.Post("/compute/hash-verify", p.ComputeHandler.HashVerify)

		// Async Order Status check
		api.Get("/orders/status/{uuid}", p.OrderHandler.GetOrderStatus)

		// Authenticated Routes
		api.Group(func(auth chi.Router) {
			auth.Use(p.AuthMiddleware.Authenticate)

			// Ultra-Light Authenticated: Stateless JWT verify
			auth.Get("/ping", p.PingHandler.Ping)

			// Medium: User order history
			auth.Get("/orders/my-history", p.OrderHandler.GetMyHistory)

			// Medium: Standard transactional create order
			auth.Post("/orders", p.OrderHandler.CreateOrderStandard)

			// Heavy DB Lock: Pessimistic Row Locking create order
			auth.Post("/orders/sync", p.OrderHandler.CreateOrderSync)

			// Async Queue: Buffered stream order
			auth.Post("/orders/async", p.OrderHandler.CreateOrderAsync)
		})
	})

	return r
}
