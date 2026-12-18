package middleware

import (
	"fmt"
	"net/http"
	"time"
)

type responseWriterInterceptor struct {
	http.ResponseWriter
	statusCode int
}

func (w *responseWriterInterceptor) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

func ServerTiming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		interceptor := &responseWriterInterceptor{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		next.ServeHTTP(interceptor, r)

		duration := time.Since(start)
		durationMs := float64(duration.Microseconds()) / 1000.0

		// Set response header timing metrics
		w.Header().Set("X-Server-Time-Ms", fmt.Sprintf("%.2f", durationMs))
		w.Header().Set("Server-Timing", fmt.Sprintf("total;dur=%.2f", durationMs))
	})
}
