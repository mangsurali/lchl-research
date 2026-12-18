package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/benchmark/backend/internal/domain"
	"github.com/benchmark/backend/internal/repository"
	"github.com/google/uuid"
)

type OrderService struct {
	orderRepo   *repository.OrderRepo
	productRepo *repository.ProductRepo
	redisRepo   *repository.RedisRepo
}

func NewOrderService(
	orderRepo *repository.OrderRepo,
	productRepo *repository.ProductRepo,
	redisRepo *repository.RedisRepo,
) *OrderService {
	return &OrderService{
		orderRepo:   orderRepo,
		productRepo: productRepo,
		redisRepo:   redisRepo,
	}
}

// 1. Standard Create Order (Baseline Transactional)
func (s *OrderService) CreateOrderStandard(ctx context.Context, userID string, req *domain.CreateOrderRequest) (*domain.CreateOrderResponse, error) {
	if len(req.Items) == 0 {
		return nil, errors.New("order must contain at least one item")
	}

	tx, err := s.orderRepo.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Sort product IDs to prevent deadlocks across concurrent standard orders
	sortedItems := make([]domain.CreateOrderItemRequest, len(req.Items))
	copy(sortedItems, req.Items)
	sort.Slice(sortedItems, func(i, j int) bool {
		return sortedItems[i].ProductID < sortedItems[j].ProductID
	})

	var totalAmount float64
	var orderItems []domain.OrderItem
	var ledgerEntries []domain.StockAuditLedger

	for _, item := range sortedItems {
		if item.Quantity <= 0 {
			return nil, fmt.Errorf("invalid quantity %d for product %d", item.Quantity, item.ProductID)
		}

		p, err := s.productRepo.GetByIDTx(ctx, tx, item.ProductID)
		if err != nil {
			return nil, fmt.Errorf("product %d not found: %w", item.ProductID, err)
		}

		if p.StockQuantity < item.Quantity {
			return nil, fmt.Errorf("insufficient stock for product %s (available: %d, requested: %d)", p.SKU, p.StockQuantity, item.Quantity)
		}

		newStock, err := s.productRepo.DeductStock(ctx, tx, item.ProductID, item.Quantity)
		if err != nil {
			return nil, err
		}

		subtotal := float64(item.Quantity) * p.UnitPrice
		totalAmount += subtotal

		orderItems = append(orderItems, domain.OrderItem{
			ProductID: item.ProductID,
			Quantity:  item.Quantity,
			UnitPrice: p.UnitPrice,
			Subtotal:  subtotal,
		})

		ledgerEntries = append(ledgerEntries, domain.StockAuditLedger{
			ProductID:     item.ProductID,
			Delta:         -item.Quantity,
			PreviousStock: p.StockQuantity,
			CurrentStock:  newStock,
			RecordedAt:    time.Now().UTC(),
		})
	}

	orderUUID := uuid.New().String()
	hashSig := s.generateHashSignature(orderUUID, userID, totalAmount)

	order := &domain.Order{
		OrderUUID:     orderUUID,
		UserID:        userID,
		TotalAmount:   totalAmount,
		Status:        "COMPLETED",
		HashSignature: hashSig,
		CreatedAt:     time.Now().UTC(),
	}

	orderID, err := s.orderRepo.InsertOrder(ctx, tx, order)
	if err != nil {
		return nil, err
	}

	for i := range orderItems {
		orderItems[i].OrderID = orderID
	}
	for i := range ledgerEntries {
		orderIDCopy := orderID
		ledgerEntries[i].OrderID = &orderIDCopy
	}

	if err := s.orderRepo.InsertOrderItems(ctx, tx, orderItems); err != nil {
		return nil, err
	}
	if err := s.orderRepo.InsertStockAuditLedger(ctx, tx, ledgerEntries); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	return &domain.CreateOrderResponse{
		OrderUUID:     orderUUID,
		Status:        "COMPLETED",
		TotalAmount:   totalAmount,
		ItemsCount:    len(orderItems),
		HashSignature: hashSig,
		CreatedAt:     order.CreatedAt,
	}, nil
}

// 2. High Lock Contention Order (Pessimistic Row Lock FOR UPDATE + Redis Lock)
func (s *OrderService) CreateOrderSyncWithLock(ctx context.Context, userID string, req *domain.CreateOrderRequest) (*domain.CreateOrderResponse, error) {
	if len(req.Items) == 0 {
		return nil, errors.New("order must contain at least one item")
	}

	targetProductID := req.Items[0].ProductID
	lockKey := fmt.Sprintf("lock:product:%d", targetProductID)

	// Step 1: Distributed Idempotency Lock via Redis (NX EX 5s)
	acquired, err := s.redisRepo.AcquireLock(ctx, lockKey, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("distributed lock error: %w", err)
	}
	if !acquired {
		return nil, fmt.Errorf("high contention: lock for product %d currently held by another worker/request", targetProductID)
	}
	defer s.redisRepo.ReleaseLock(context.Background(), lockKey)

	// Step 2: Open SQL transaction
	tx, err := s.orderRepo.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var totalAmount float64
	var orderItems []domain.OrderItem
	var ledgerEntries []domain.StockAuditLedger
	var affectedProductIDs []int

	for _, item := range req.Items {
		if item.Quantity <= 0 {
			return nil, fmt.Errorf("invalid quantity %d for product %d", item.Quantity, item.ProductID)
		}

		// Step 3: Pessimistic Row Lock (SELECT ... FOR UPDATE)
		p, err := s.productRepo.GetByIDForUpdate(ctx, tx, item.ProductID)
		if err != nil {
			return nil, fmt.Errorf("failed to lock product %d: %w", item.ProductID, err)
		}

		if p.StockQuantity < item.Quantity {
			return nil, fmt.Errorf("insufficient stock for product %s (stock: %d, req: %d)", p.SKU, p.StockQuantity, item.Quantity)
		}

		// Step 4: Stock deduction
		newStock, err := s.productRepo.DeductStock(ctx, tx, item.ProductID, item.Quantity)
		if err != nil {
			return nil, err
		}

		subtotal := float64(item.Quantity) * p.UnitPrice
		totalAmount += subtotal
		affectedProductIDs = append(affectedProductIDs, item.ProductID)

		orderItems = append(orderItems, domain.OrderItem{
			ProductID: item.ProductID,
			Quantity:  item.Quantity,
			UnitPrice: p.UnitPrice,
			Subtotal:  subtotal,
		})

		ledgerEntries = append(ledgerEntries, domain.StockAuditLedger{
			ProductID:     item.ProductID,
			Delta:         -item.Quantity,
			PreviousStock: p.StockQuantity,
			CurrentStock:  newStock,
			RecordedAt:    time.Now().UTC(),
		})
	}

	orderUUID := uuid.New().String()
	hashSig := s.generateHashSignature(orderUUID, userID, totalAmount)

	order := &domain.Order{
		OrderUUID:     orderUUID,
		UserID:        userID,
		TotalAmount:   totalAmount,
		Status:        "COMPLETED",
		HashSignature: hashSig,
		CreatedAt:     time.Now().UTC(),
	}

	orderID, err := s.orderRepo.InsertOrder(ctx, tx, order)
	if err != nil {
		return nil, err
	}

	for i := range orderItems {
		orderItems[i].OrderID = orderID
	}
	for i := range ledgerEntries {
		orderIDCopy := orderID
		ledgerEntries[i].OrderID = &orderIDCopy
	}

	if err := s.orderRepo.InsertOrderItems(ctx, tx, orderItems); err != nil {
		return nil, err
	}
	if err := s.orderRepo.InsertStockAuditLedger(ctx, tx, ledgerEntries); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	// Step 5: Invalidate Redis Cache for locked hot items
	go func(ids []int) {
		bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for _, id := range ids {
			_ = s.redisRepo.InvalidateProductCache(bgCtx, id)
		}
	}(affectedProductIDs)

	return &domain.CreateOrderResponse{
		OrderUUID:     orderUUID,
		Status:        "COMPLETED",
		TotalAmount:   totalAmount,
		ItemsCount:    len(orderItems),
		HashSignature: hashSig,
		CreatedAt:     order.CreatedAt,
	}, nil
}

// 3. Asynchronous Buffered Order (Queue & Worker Pipeline)
func (s *OrderService) CreateOrderAsync(ctx context.Context, userID string, req *domain.CreateOrderRequest) (*domain.AsyncOrderResponse, error) {
	// Step 1: In-memory basic payload validation
	if len(req.Items) == 0 {
		return nil, errors.New("items list cannot be empty")
	}
	for _, itm := range req.Items {
		if itm.ProductID <= 0 || itm.Quantity <= 0 {
			return nil, errors.New("invalid product id or quantity")
		}
	}

	// Step 2: Generate Order UUID & Lightweight HMAC Checksum
	orderUUID := uuid.New().String()
	itemsBytes, err := json.Marshal(req.Items)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize items: %w", err)
	}
	checksum := s.generateHMAC(orderUUID, string(itemsBytes))
	createdAt := time.Now().UTC()

	// Step 3: Store initial order state in Redis Hash
	orderHash := map[string]interface{}{
		"order_uuid":  orderUUID,
		"user_id":     userID,
		"status":      "ASYNC_QUEUED",
		"items_count": len(req.Items),
		"items_data":  string(itemsBytes),
		"checksum":    checksum,
		"created_at":  createdAt.Format(time.RFC3339),
	}
	if err := s.redisRepo.SetOrderStatus(ctx, orderUUID, orderHash); err != nil {
		return nil, fmt.Errorf("failed to save order state to redis: %w", err)
	}

	// Step 4: Push job to Redis Stream stream:orders:process
	streamValues := map[string]interface{}{
		"order_uuid": orderUUID,
		"user_id":    userID,
		"items":      string(itemsBytes),
		"checksum":   checksum,
		"created_at": createdAt.Format(time.RFC3339),
	}
	if _, err := s.redisRepo.XAddOrderStream(ctx, "stream:orders:process", streamValues); err != nil {
		return nil, fmt.Errorf("failed to push to redis stream: %w", err)
	}

	// Step 5: Immediately return HTTP 202 Accepted
	return &domain.AsyncOrderResponse{
		OrderUUID: orderUUID,
		Status:    "ASYNC_QUEUED",
		Message:   "Order submitted to asynchronous stream worker pipeline",
		CreatedAt: createdAt,
	}, nil
}

func (s *OrderService) GetOrderStatus(ctx context.Context, orderUUID string) (*domain.OrderStatusResponse, error) {
	statusMap, err := s.redisRepo.GetOrderStatus(ctx, orderUUID)
	if err == nil && len(statusMap) > 0 {
		itemsCount, _ := strconv.Atoi(statusMap["items_count"])
		return &domain.OrderStatusResponse{
			OrderUUID:   orderUUID,
			Status:      statusMap["status"],
			UserID:      statusMap["user_id"],
			ItemsCount:  itemsCount,
			TotalAmount: statusMap["total_amount"],
			CreatedAt:   statusMap["created_at"],
			ProcessedAt: statusMap["processed_at"],
			Error:       statusMap["error"],
		}, nil
	}

	return nil, fmt.Errorf("order status for %s not found", orderUUID)
}

func (s *OrderService) GetOrderHistory(ctx context.Context, userID string, limit int) ([]domain.Order, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	return s.orderRepo.GetOrdersByUserID(ctx, userID, limit)
}

func (s *OrderService) generateHashSignature(orderUUID, userID string, totalAmount float64) string {
	raw := fmt.Sprintf("%s:%s:%.2f:%d", orderUUID, userID, totalAmount, time.Now().UnixNano())
	h := sha256.New()
	h.Write([]byte(raw))
	return hex.EncodeToString(h.Sum(nil))
}

func (s *OrderService) generateHMAC(orderUUID, payload string) string {
	mac := hmac.New(sha256.New, []byte("benchmark-secret-key-salt"))
	mac.Write([]byte(orderUUID + payload))
	return hex.EncodeToString(mac.Sum(nil))
}
