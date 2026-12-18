package config

import (
	"os"
	"strconv"
)

type Config struct {
	Port            string
	DatabaseURL     string
	RedisAddr       string
	RedisPassword   string
	RedisDB         int
	KeycloakJWKSURL string
	AllowDevToken   bool
	MaxDBConns      int32
	MinDBConns      int32
}

func LoadConfig() *Config {
	port := getEnv("PORT", "8080")
	dbURL := getEnv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/app_db?sslmode=disable")
	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	redisPass := getEnv("REDIS_PASSWORD", "")
	redisDBStr := getEnv("REDIS_DB", "0")
	redisDB, _ := strconv.Atoi(redisDBStr)

	jwksURL := getEnv("KEYCLOAK_JWKS_URL", "http://keycloak:8080/realms/benchmark-realm/protocol/openid-connect/certs")
	allowDevToken := getEnv("ALLOW_DEV_TOKEN", "true") == "true"

	maxConnsStr := getEnv("MAX_DB_CONNS", "50")
	maxConns, err := strconv.Atoi(maxConnsStr)
	if err != nil || maxConns <= 0 {
		maxConns = 50
	}

	minConnsStr := getEnv("MIN_DB_CONNS", "5")
	minConns, err := strconv.Atoi(minConnsStr)
	if err != nil || minConns <= 0 {
		minConns = 5
	}

	return &Config{
		Port:            port,
		DatabaseURL:     dbURL,
		RedisAddr:       redisAddr,
		RedisPassword:   redisPass,
		RedisDB:         redisDB,
		KeycloakJWKSURL: jwksURL,
		AllowDevToken:   allowDevToken,
		MaxDBConns:      int32(maxConns),
		MinDBConns:      int32(minConns),
	}
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}
