package domain

import (
	"time"
)

type Product struct {
	ID            int       `json:"id"`
	SKU           string    `json:"sku"`
	Name          string    `json:"name"`
	StockQuantity int       `json:"stock_quantity"`
	UnitPrice     float64   `json:"unit_price"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
}

type Order struct {
	ID            int64       `json:"id"`
	OrderUUID     string      `json:"order_uuid"`
	UserID        string      `json:"user_id"`
	TotalAmount   float64     `json:"total_amount"`
	Status        string      `json:"status"` // PENDING, COMPLETED, FAILED, ASYNC_QUEUED
	HashSignature string      `json:"hash_signature"`
	CreatedAt     time.Time   `json:"created_at"`
	Items         []OrderItem `json:"items,omitempty"`
}

type OrderItem struct {
	ID        int64   `json:"id"`
	OrderID   int64   `json:"order_id"`
	ProductID int     `json:"product_id"`
	Quantity  int     `json:"quantity"`
	UnitPrice float64 `json:"unit_price"`
	Subtotal  float64 `json:"subtotal"`
}

type StockAuditLedger struct {
	ID            int64     `json:"id"`
	ProductID     int       `json:"product_id"`
	OrderID       *int64    `json:"order_id"`
	Delta         int       `json:"delta"`
	PreviousStock int       `json:"previous_stock"`
	CurrentStock  int       `json:"current_stock"`
	RecordedAt    time.Time `json:"recorded_at"`
}

type CreateOrderItemRequest struct {
	ProductID int `json:"product_id"`
	Quantity  int `json:"quantity"`
}

type CreateOrderRequest struct {
	Items []CreateOrderItemRequest `json:"items"`
}

type CreateOrderResponse struct {
	OrderUUID     string    `json:"order_uuid"`
	Status        string    `json:"status"`
	TotalAmount   float64   `json:"total_amount"`
	ItemsCount    int       `json:"items_count"`
	HashSignature string    `json:"hash_signature"`
	CreatedAt     time.Time `json:"created_at"`
}

type AsyncOrderResponse struct {
	OrderUUID string    `json:"order_uuid"`
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type OrderStatusResponse struct {
	OrderUUID   string `json:"order_uuid"`
	Status      string `json:"status"`
	UserID      string `json:"user_id,omitempty"`
	ItemsCount  int    `json:"items_count,omitempty"`
	TotalAmount string `json:"total_amount,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"`
	ProcessedAt string `json:"processed_at,omitempty"`
	Error       string `json:"error,omitempty"`
}

type ComputeHashRequest struct {
	Payload    string `json:"payload"`
	Iterations int    `json:"iterations"`
}

type ComputeHashResponse struct {
	Iterations int     `json:"iterations"`
	HashResult string  `json:"hash_result"`
	DurationMs float64 `json:"duration_ms"`
	Algorithm  string  `json:"algorithm"`
}

type HourlyAggregate struct {
	Hour       string  `json:"hour"`
	OrderCount int64   `json:"order_count"`
	Revenue    float64 `json:"revenue"`
}

type ProductSalesAggregate struct {
	ProductID int     `json:"product_id"`
	SKU       string  `json:"sku"`
	Name      string  `json:"name"`
	TotalSold int64   `json:"total_sold"`
	Revenue   float64 `json:"revenue"`
}

type AnalyticsReportResponse struct {
	GeneratedAt   time.Time               `json:"generated_at"`
	DaysWindow    int                     `json:"days_window"`
	TotalOrders   int64                   `json:"total_orders"`
	TotalRevenue  float64                 `json:"total_revenue"`
	AvgOrderValue float64                 `json:"avg_order_value"`
	HourlyTrend   []HourlyAggregate       `json:"hourly_trend"`
	TopProducts   []ProductSalesAggregate `json:"top_products"`
	CacheStatus   string                  `json:"cache_status"`
	QueryTimeMs   float64                 `json:"query_time_ms"`
}

type UserClaims struct {
	UserID   string   `json:"user_id"`
	Username string   `json:"username"`
	Roles    []string `json:"roles"`
}
