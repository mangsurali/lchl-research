package telemetry

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisInspector struct {
	client      *redis.Client
	streamKey   string
	groupName   string
	prevBacklog int64
	prevTime    time.Time
}

func NewRedisInspector(addr string, streamKey, groupName string) *RedisInspector {
	rdb := redis.NewClient(&redis.Options{
		Addr:         addr,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	})

	return &RedisInspector{
		client:    rdb,
		streamKey: streamKey,
		groupName: groupName,
		prevTime:  time.Now(),
	}
}

func (r *RedisInspector) InspectStream(ctx context.Context) (int64, float64, error) {
	// 1. Fetch Stream Length (Total messages currently in stream)
	length, err := r.client.XLen(ctx, r.streamKey).Result()
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get stream length for %s: %w", r.streamKey, err)
	}

	// 2. Fetch consumer group lag if group exists
	groups, err := r.client.XInfoGroups(ctx, r.streamKey).Result()
	var lag int64 = length
	if err == nil {
		for _, g := range groups {
			if g.Name == r.groupName {
				lag = g.Lag
				if lag < 0 {
					lag = length
				}
				break
			}
		}
	}

	now := time.Now()
	var growthRate float64
	if !r.prevTime.IsZero() {
		elapsedSec := now.Sub(r.prevTime).Seconds()
		if elapsedSec > 0 {
			growthRate = float64(lag-r.prevBacklog) / elapsedSec
			if growthRate < 0 {
				growthRate = 0
			}
		}
	}

	r.prevBacklog = lag
	r.prevTime = now

	return lag, growthRate, nil
}

func (r *RedisInspector) Close() error {
	return r.client.Close()
}
