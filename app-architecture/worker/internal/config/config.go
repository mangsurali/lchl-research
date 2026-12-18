package config

import (
	"os"
	"strconv"
)

type Config struct {
	MetricsPort  string
	DatabaseURL  string
	RedisAddr    string
	RedisPassword string
	RedisDB      int
	StreamName   string
	GroupName    string
	ConsumerName string
	BatchSize    int64
	BlockTimeoutMs int64
}

func LoadConfig() *Config {
	metricsPort := getEnv("METRICS_PORT", "9090")
	dbURL := getEnv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/app_db?sslmode=disable")
	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	redisPassword := getEnv("REDIS_PASSWORD", "")
	redisDBStr := getEnv("REDIS_DB", "0")
	redisDB, _ := strconv.Atoi(redisDBStr)

	streamName := getEnv("STREAM_NAME", "stream:orders:process")
	groupName := getEnv("GROUP_NAME", "benchmark_group")

	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "worker-default"
	}
	consumerName := getEnv("CONSUMER_NAME", "worker-"+hostname)

	batchSizeStr := getEnv("BATCH_SIZE", "20")
	batchSize, err := strconv.ParseInt(batchSizeStr, 10, 64)
	if err != nil || batchSize <= 0 {
		batchSize = 20
	}

	blockTimeoutStr := getEnv("BLOCK_TIMEOUT_MS", "2000")
	blockTimeout, err := strconv.ParseInt(blockTimeoutStr, 10, 64)
	if err != nil || blockTimeout <= 0 {
		blockTimeout = 2000
	}

	return &Config{
		MetricsPort:    metricsPort,
		DatabaseURL:    dbURL,
		RedisAddr:      redisAddr,
		RedisPassword:  redisPassword,
		RedisDB:        redisDB,
		StreamName:     streamName,
		GroupName:      groupName,
		ConsumerName:   consumerName,
		BatchSize:      batchSize,
		BlockTimeoutMs: blockTimeout,
	}
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
