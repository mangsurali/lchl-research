package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/benchmark/backend/internal/config"
	"github.com/benchmark/backend/internal/domain"
	"github.com/redis/go-redis/v9"
)

type RedisRepo struct {
	client *redis.Client
}

func NewRedisRepo(cfg *config.Config) (*RedisRepo, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:         cfg.RedisAddr,
		Password:     cfg.RedisPassword,
		DB:           cfg.RedisDB,
		PoolSize:     100,
		MinIdleConns: 10,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Printf("Warning: Redis ping failed during startup (will retry on demand): %v", err)
	} else {
		log.Printf("Connected to Redis successfully (%s)", cfg.RedisAddr)
	}

	return &RedisRepo{client: rdb}, nil
}

func (r *RedisRepo) Client() *redis.Client {
	return r.client
}

// Product Cache
func (r *RedisRepo) GetProductCache(ctx context.Context, id int) (*domain.Product, error) {
	key := fmt.Sprintf("cache:product:%d", id)
	val, err := r.client.Get(ctx, key).Bytes()
	if err != nil {
		return nil, err
	}

	var p domain.Product
	if err := json.Unmarshal(val, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *RedisRepo) SetProductCache(ctx context.Context, p *domain.Product, ttl time.Duration) error {
	key := fmt.Sprintf("cache:product:%d", p.ID)
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return r.client.Set(ctx, key, data, ttl).Err()
}

func (r *RedisRepo) InvalidateProductCache(ctx context.Context, id int) error {
	key := fmt.Sprintf("cache:product:%d", id)
	return r.client.Del(ctx, key).Err()
}

// Distributed Idempotency Lock
func (r *RedisRepo) AcquireLock(ctx context.Context, lockKey string, ttl time.Duration) (bool, error) {
	ok, err := r.client.SetNX(ctx, lockKey, "locked", ttl).Result()
	return ok, err
}

func (r *RedisRepo) ReleaseLock(ctx context.Context, lockKey string) error {
	return r.client.Del(ctx, lockKey).Err()
}

// Order Status in Hash
func (r *RedisRepo) SetOrderStatus(ctx context.Context, orderUUID string, fields map[string]interface{}) error {
	key := fmt.Sprintf("order:%s", orderUUID)
	return r.client.HSet(ctx, key, fields).Err()
}

func (r *RedisRepo) GetOrderStatus(ctx context.Context, orderUUID string) (map[string]string, error) {
	key := fmt.Sprintf("order:%s", orderUUID)
	return r.client.HGetAll(ctx, key).Result()
}

// Stream Push (XADD)
func (r *RedisRepo) XAddOrderStream(ctx context.Context, streamName string, values map[string]interface{}) (string, error) {
	args := &redis.XAddArgs{
		Stream: streamName,
		Values: values,
	}
	return r.client.XAdd(ctx, args).Result()
}

// Analytics Cache
func (r *RedisRepo) GetAnalyticsCache(ctx context.Context, key string) ([]byte, error) {
	return r.client.Get(ctx, key).Bytes()
}

func (r *RedisRepo) SetAnalyticsCache(ctx context.Context, key string, data []byte, ttl time.Duration) error {
	return r.client.Set(ctx, key, data, ttl).Err()
}

func (r *RedisRepo) Close() error {
	if r.client != nil {
		return r.client.Close()
	}
	return nil
}
