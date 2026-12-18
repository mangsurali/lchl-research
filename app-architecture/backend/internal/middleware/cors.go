package middleware

import (
	"net/http"

	"github.com/go-chi/cors"
)

func Cors() func(http.Handler) http.Handler {
	return cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token", "X-Cache-Bypass"},
		ExposedHeaders:   []string{"Link", "X-Server-Time-Ms", "X-Cache", "Server-Timing"},
		AllowCredentials: false,
		MaxAge:           300,
	})
}
