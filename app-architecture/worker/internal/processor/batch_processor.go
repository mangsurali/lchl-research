package processor

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/redis/go-redis/v9"
)

var (
	WorkerBatchesTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "worker_batches_processed_total",
			Help: "Total count of order batches processed by the worker.",
		},
	)

	WorkerOrdersProcessedTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "worker_orders_processed_total",
			Help: "Total count of individual orders processed by the worker by status.",
		},
		[]string{"status"},
	)

	WorkerBatchSize = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "worker_batch_size",
			Help:    "Distribution of batch sizes processed.",
			Buckets: []float64{1, 2, 5, 10, 15, 20},
		},
	)

	WorkerProcessingDuration = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name: "worker_processing_duration_seconds",
			Help: "Duration of batch processing transaction in seconds.",
			Buckets: []float64{
				0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.0,
			},
		},
	)

	WorkerAckRateTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "worker_ack_rate_total",
			Help: "Total number of acknowledged Redis stream messages.",
		},
	)
)

type OrderItemPayload struct {
	ProductID int `json:"product_id"`
	Quantity  int `json:"quantity"`
}

type OrderBatchItem struct {
	MessageID string
	OrderUUID string
	UserID    string
	Items     []OrderItemPayload
	Checksum  string
	CreatedAt string
}

type ProductStockInfo struct {
	ID            int
	SKU           string
	StockQuantity int
	UnitPrice     float64
}

type BatchProcessor struct {
	pool        *pgxpool.Pool
	redisClient *redis.Client
	streamName  string
	groupName   string
}

func NewBatchProcessor(pool *pgxpool.Pool, redisClient *redis.Client, streamName, groupName string) *BatchProcessor {
	return &BatchProcessor{
		pool:        pool,
		redisClient: redisClient,
		streamName:  streamName,
		groupName:   groupName,
	}
}

func (p *BatchProcessor) ProcessBatch(ctx context.Context, messages []redis.XMessage) error {
	if len(messages) == 0 {
		return nil
	}

	start := time.Now()
	batchSize := float64(len(messages))
	WorkerBatchSize.Observe(batchSize)
	WorkerBatchesTotal.Inc()

	// 1. Parse all messages into structured batch items
	var batch []OrderBatchItem
	var msgIDs []string

	for _, msg := range messages {
		msgIDs = append(msgIDs, msg.ID)
		orderUUID, _ := msg.Values["order_uuid"].(string)
		userID, _ := msg.Values["user_id"].(string)
		itemsRaw, _ := msg.Values["items"].(string)
		checksum, _ := msg.Values["checksum"].(string)
		createdAt, _ := msg.Values["created_at"].(string)

		var items []OrderItemPayload
		if err := json.Unmarshal([]byte(itemsRaw), &items); err != nil {
			log.Printf("Worker: corrupt payload for message %s (uuid: %s): %v", msg.ID, orderUUID, err)
			continue
		}

		batch = append(batch, OrderBatchItem{
			MessageID: msg.ID,
			OrderUUID: orderUUID,
			UserID:    userID,
			Items:     items,
			Checksum:  checksum,
			CreatedAt: createdAt,
		})
	}

	if len(batch) == 0 {
		// Acknowledge invalid messages so they don't block
		p.redisClient.XAck(ctx, p.streamName, p.groupName, msgIDs...)
		WorkerAckRateTotal.Add(float64(len(msgIDs)))
		return nil
	}

	// 2. Gather unique product IDs and sort them to prevent DB deadlocks
	productIDMap := make(map[int]bool)
	for _, item := range batch {
		for _, itm := range item.Items {
			productIDMap[itm.ProductID] = true
		}
	}

	var productIDs []int
	for id := range productIDMap {
		productIDs = append(productIDs, id)
	}
	sort.Ints(productIDs)

	// 3. Open Single SQL Transaction to PgBouncer
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		log.Printf("Worker: failed to start transaction: %v", err)
		return err
	}
	defer tx.Rollback(ctx)

	// 4. Batch Inventory Locking: SELECT ... FOR UPDATE
	lockQuery := `
		SELECT id, sku, stock_quantity, unit_price
		FROM products
		WHERE id = ANY($1)
		ORDER BY id
		FOR UPDATE
	`
	rows, err := tx.Query(ctx, lockQuery, productIDs)
	if err != nil {
		p.handleBatchFailure(ctx, batch, msgIDs, fmt.Sprintf("database lock query failed: %v", err))
		return err
	}

	stocks := make(map[int]*ProductStockInfo)
	for rows.Next() {
		var s ProductStockInfo
		if err := rows.Scan(&s.ID, &s.SKU, &s.StockQuantity, &s.UnitPrice); err != nil {
			rows.Close()
			p.handleBatchFailure(ctx, batch, msgIDs, fmt.Sprintf("row scan failed: %v", err))
			return err
		}
		stocks[s.ID] = &s
	}
	rows.Close()

	// 5. Verify stock availability across entire batch
	tempStock := make(map[int]int)
	for id, s := range stocks {
		tempStock[id] = s.StockQuantity
	}

	type OrderResolved struct {
		Item        OrderBatchItem
		TotalAmount float64
	}
	var resolvedOrders []OrderResolved

	for _, order := range batch {
		var orderTotal float64
		hasEnoughStock := true

		for _, itm := range order.Items {
			s, exists := stocks[itm.ProductID]
			if !exists || tempStock[itm.ProductID] < itm.Quantity {
				hasEnoughStock = false
				break
			}
			tempStock[itm.ProductID] -= itm.Quantity
			orderTotal += float64(itm.Quantity) * s.UnitPrice
		}

		if !hasEnoughStock {
			// Fail this batch transaction due to insufficient stock
			p.handleBatchFailure(ctx, batch, msgIDs, "insufficient stock for one or more items in batch")
			return nil
		}

		resolvedOrders = append(resolvedOrders, OrderResolved{
			Item:        order,
			TotalAmount: orderTotal,
		})
	}

	// 6. Update Product Stocks
	for id, newQty := range tempStock {
		delta := stocks[id].StockQuantity - newQty
		if delta > 0 {
			updateStockQuery := `
				UPDATE products
				SET stock_quantity = stock_quantity - $2,
				    version = version + 1
				WHERE id = $1
			`
			if _, err := tx.Exec(ctx, updateStockQuery, id, delta); err != nil {
				p.handleBatchFailure(ctx, batch, msgIDs, fmt.Sprintf("stock update failed for product %d: %v", id, err))
				return err
			}
		}
	}

	// 7. Batch Insert Orders, Order Items, and Stock Audit Ledgers
	now := time.Now().UTC()
	for _, res := range resolvedOrders {
		insertOrderQuery := `
			INSERT INTO orders (order_uuid, user_id, total_amount, status, hash_signature, created_at)
			VALUES ($1, $2, $3, 'COMPLETED', $4, $5)
			RETURNING id
		`
		var orderID int64
		err := tx.QueryRow(ctx, insertOrderQuery, res.Item.OrderUUID, res.Item.UserID, res.TotalAmount, res.Item.Checksum, now).Scan(&orderID)
		if err != nil {
			p.handleBatchFailure(ctx, batch, msgIDs, fmt.Sprintf("order insert failed: %v", err))
			return err
		}

		for _, itm := range res.Item.Items {
			subtotal := float64(itm.Quantity) * stocks[itm.ProductID].UnitPrice
			insertItemQuery := `
				INSERT INTO order_items (order_id, product_id, quantity, unit_price, subtotal)
				VALUES ($1, $2, $3, $4, $5)
			`
			if _, err := tx.Exec(ctx, insertItemQuery, orderID, itm.ProductID, itm.Quantity, stocks[itm.ProductID].UnitPrice, subtotal); err != nil {
				p.handleBatchFailure(ctx, batch, msgIDs, fmt.Sprintf("order items insert failed: %v", err))
				return err
			}

			insertLedgerQuery := `
				INSERT INTO stock_audit_ledger (product_id, order_id, delta, previous_stock, current_stock, recorded_at)
				VALUES ($1, $2, $3, $4, $5, $6)
			`
			if _, err := tx.Exec(ctx, insertLedgerQuery, itm.ProductID, orderID, -itm.Quantity, stocks[itm.ProductID].StockQuantity, tempStock[itm.ProductID], now); err != nil {
				p.handleBatchFailure(ctx, batch, msgIDs, fmt.Sprintf("ledger insert failed: %v", err))
				return err
			}
		}
	}

	// 8. Commit Single SQL Transaction
	if err := tx.Commit(ctx); err != nil {
		p.handleBatchFailure(ctx, batch, msgIDs, fmt.Sprintf("commit failed: %v", err))
		return err
	}

	// 9. Update status in Redis to COMPLETED and XACK
	pipe := p.redisClient.Pipeline()
	for _, res := range resolvedOrders {
		orderKey := fmt.Sprintf("order:%s", res.Item.OrderUUID)
		pipe.HSet(ctx, orderKey, map[string]interface{}{
			"status":       "COMPLETED",
			"total_amount": fmt.Sprintf("%.2f", res.TotalAmount),
			"processed_at": time.Now().UTC().Format(time.RFC3339),
		})
	}
	pipe.XAck(ctx, p.streamName, p.groupName, msgIDs...)
	if _, err := pipe.Exec(ctx); err != nil {
		log.Printf("Worker: Redis pipeline post-commit error: %v", err)
	}

	duration := time.Since(start).Seconds()
	WorkerProcessingDuration.Observe(duration)
	WorkerOrdersProcessedTotal.WithLabelValues("COMPLETED").Add(float64(len(resolvedOrders)))
	WorkerAckRateTotal.Add(float64(len(msgIDs)))

	log.Printf("Worker: successfully processed batch of %d orders in %.2fms", len(resolvedOrders), duration*1000)
	return nil
}

func (p *BatchProcessor) handleBatchFailure(ctx context.Context, batch []OrderBatchItem, msgIDs []string, errMsg string) {
	log.Printf("Worker: batch failure: %s", errMsg)
	WorkerOrdersProcessedTotal.WithLabelValues("FAILED").Add(float64(len(batch)))

	pipe := p.redisClient.Pipeline()
	for _, item := range batch {
		orderKey := fmt.Sprintf("order:%s", item.OrderUUID)
		pipe.HSet(ctx, orderKey, map[string]interface{}{
			"status":       "FAILED",
			"error":        errMsg,
			"processed_at": time.Now().UTC().Format(time.RFC3339),
		})
	}
	// Acknowledge failed messages from current group to avoid poison pills
	pipe.XAck(ctx, p.streamName, p.groupName, msgIDs...)
	if _, err := pipe.Exec(ctx); err != nil {
		log.Printf("Worker: Redis failure pipeline error: %v", err)
	}
	WorkerAckRateTotal.Add(float64(len(msgIDs)))
}
