package consumer

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/benchmark/worker/internal/config"
	"github.com/benchmark/worker/internal/processor"
	"github.com/redis/go-redis/v9"
)

type StreamConsumer struct {
	cfg       *config.Config
	rdb       *redis.Client
	processor *processor.BatchProcessor
}

func NewStreamConsumer(cfg *config.Config, rdb *redis.Client, processor *processor.BatchProcessor) *StreamConsumer {
	return &StreamConsumer{
		cfg:       cfg,
		rdb:       rdb,
		processor: processor,
	}
}

func (c *StreamConsumer) Start(ctx context.Context) {
	c.ensureConsumerGroup(ctx)

	log.Printf("Worker Consumer [%s] started listening on stream '%s', group '%s' (batch: %d, block: %dms)...",
		c.cfg.ConsumerName, c.cfg.StreamName, c.cfg.GroupName, c.cfg.BatchSize, c.cfg.BlockTimeoutMs)

	for {
		select {
		case <-ctx.Done():
			log.Println("Worker consumer loop terminating due to context cancellation...")
			return
		default:
			// XREADGROUP GROUP benchmark_group worker-<pod_name> COUNT 20 BLOCK 2000 STREAMS stream:orders:process >
			streams, err := c.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
				Group:    c.cfg.GroupName,
				Consumer: c.cfg.ConsumerName,
				Streams:  []string{c.cfg.StreamName, ">"},
				Count:    c.cfg.BatchSize,
				Block:    time.Duration(c.cfg.BlockTimeoutMs) * time.Millisecond,
			}).Result()

			if err != nil {
				if errors.Is(err, redis.Nil) || errors.Is(err, context.Canceled) {
					// Timeout with no new messages, normal loop
					continue
				}
				log.Printf("Worker XReadGroup error: %v (retrying in 1s)", err)
				time.Sleep(1 * time.Second)
				continue
			}

			for _, stream := range streams {
				if len(stream.Messages) > 0 {
					if err := c.processor.ProcessBatch(ctx, stream.Messages); err != nil {
						log.Printf("Worker ProcessBatch error: %v", err)
					}
				}
			}
		}
	}
}

func (c *StreamConsumer) ensureConsumerGroup(ctx context.Context) {
	err := c.rdb.XGroupCreateMkStream(ctx, c.cfg.StreamName, c.cfg.GroupName, "$").Err()
	if err != nil {
		if strings.Contains(err.Error(), "BUSYGROUP") {
			log.Printf("Consumer group '%s' already exists on stream '%s'.", c.cfg.GroupName, c.cfg.StreamName)
		} else {
			log.Printf("Warning: error creating consumer group: %v (will retry on next read)", err)
		}
	} else {
		log.Printf("Created consumer group '%s' on stream '%s'.", c.cfg.GroupName, c.cfg.StreamName)
	}
}
