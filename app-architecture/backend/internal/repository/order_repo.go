package repository

import (
	"context"
	"fmt"

	"github.com/benchmark/backend/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type OrderRepo struct {
	pool *pgxpool.Pool
}

func NewOrderRepo(pool *pgxpool.Pool) *OrderRepo {
	return &OrderRepo{pool: pool}
}

func (r *OrderRepo) BeginTx(ctx context.Context) (pgx.Tx, error) {
	return r.pool.Begin(ctx)
}

func (r *OrderRepo) InsertOrder(ctx context.Context, tx pgx.Tx, o *domain.Order) (int64, error) {
	query := `
		INSERT INTO orders (order_uuid, user_id, total_amount, status, hash_signature, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`
	var id int64
	err := tx.QueryRow(ctx, query, o.OrderUUID, o.UserID, o.TotalAmount, o.Status, o.HashSignature, o.CreatedAt).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("failed to insert order: %w", err)
	}
	return id, nil
}

func (r *OrderRepo) InsertOrderItems(ctx context.Context, tx pgx.Tx, items []domain.OrderItem) error {
	batch := &pgx.Batch{}
	query := `
		INSERT INTO order_items (order_id, product_id, quantity, unit_price, subtotal)
		VALUES ($1, $2, $3, $4, $5)
	`
	for _, item := range items {
		batch.Queue(query, item.OrderID, item.ProductID, item.Quantity, item.UnitPrice, item.Subtotal)
	}

	br := tx.SendBatch(ctx, batch)
	defer br.Close()

	for range items {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("failed to batch insert order item: %w", err)
		}
	}
	return nil
}

func (r *OrderRepo) InsertStockAuditLedger(ctx context.Context, tx pgx.Tx, entries []domain.StockAuditLedger) error {
	batch := &pgx.Batch{}
	query := `
		INSERT INTO stock_audit_ledger (product_id, order_id, delta, previous_stock, current_stock, recorded_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	for _, e := range entries {
		batch.Queue(query, e.ProductID, e.OrderID, e.Delta, e.PreviousStock, e.CurrentStock, e.RecordedAt)
	}

	br := tx.SendBatch(ctx, batch)
	defer br.Close()

	for range entries {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("failed to batch insert ledger entry: %w", err)
		}
	}
	return nil
}

func (r *OrderRepo) GetOrdersByUserID(ctx context.Context, userID string, limit int) ([]domain.Order, error) {
	query := `
		SELECT id, order_uuid, user_id, total_amount, status, hash_signature, created_at
		FROM orders
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`
	rows, err := r.pool.Query(ctx, query, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orders []domain.Order
	for rows.Next() {
		var o domain.Order
		if err := rows.Scan(&o.ID, &o.OrderUUID, &o.UserID, &o.TotalAmount, &o.Status, &o.HashSignature, &o.CreatedAt); err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}
	return orders, rows.Err()
}
