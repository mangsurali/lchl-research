package repository

import (
	"context"
	"fmt"

	"github.com/benchmark/backend/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ProductRepo struct {
	pool *pgxpool.Pool
}

func NewProductRepo(pool *pgxpool.Pool) *ProductRepo {
	return &ProductRepo{pool: pool}
}

func (r *ProductRepo) GetByID(ctx context.Context, id int) (*domain.Product, error) {
	query := `
		SELECT id, sku, name, stock_quantity, unit_price, version, created_at
		FROM products
		WHERE id = $1
	`
	var p domain.Product
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&p.ID, &p.SKU, &p.Name, &p.StockQuantity, &p.UnitPrice, &p.Version, &p.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *ProductRepo) GetByIDTx(ctx context.Context, tx pgx.Tx, id int) (*domain.Product, error) {
	query := `
		SELECT id, sku, name, stock_quantity, unit_price, version, created_at
		FROM products
		WHERE id = $1
	`
	var p domain.Product
	err := tx.QueryRow(ctx, query, id).Scan(
		&p.ID, &p.SKU, &p.Name, &p.StockQuantity, &p.UnitPrice, &p.Version, &p.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *ProductRepo) GetByIDForUpdate(ctx context.Context, tx pgx.Tx, id int) (*domain.Product, error) {
	query := `
		SELECT id, sku, name, stock_quantity, unit_price, version, created_at
		FROM products
		WHERE id = $1
		FOR UPDATE
	`
	var p domain.Product
	err := tx.QueryRow(ctx, query, id).Scan(
		&p.ID, &p.SKU, &p.Name, &p.StockQuantity, &p.UnitPrice, &p.Version, &p.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *ProductRepo) GetMultipleForUpdate(ctx context.Context, tx pgx.Tx, ids []int) (map[int]*domain.Product, error) {
	query := `
		SELECT id, sku, name, stock_quantity, unit_price, version, created_at
		FROM products
		WHERE id = ANY($1)
		ORDER BY id
		FOR UPDATE
	`
	rows, err := tx.Query(ctx, query, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	products := make(map[int]*domain.Product)
	for rows.Next() {
		var p domain.Product
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.StockQuantity, &p.UnitPrice, &p.Version, &p.CreatedAt); err != nil {
			return nil, err
		}
		products[p.ID] = &p
	}
	return products, rows.Err()
}

func (r *ProductRepo) DeductStock(ctx context.Context, tx pgx.Tx, id int, quantity int) (int, error) {
	query := `
		UPDATE products
		SET stock_quantity = stock_quantity - $2,
		    version = version + 1
		WHERE id = $1 AND stock_quantity >= $2
		RETURNING stock_quantity
	`
	var newStock int
	err := tx.QueryRow(ctx, query, id, quantity).Scan(&newStock)
	if err != nil {
		return 0, fmt.Errorf("insufficient stock or update failed for product %d: %w", id, err)
	}
	return newStock, nil
}

func (r *ProductRepo) ListSample(ctx context.Context, limit int) ([]domain.Product, error) {
	query := `
		SELECT id, sku, name, stock_quantity, unit_price, version, created_at
		FROM products
		ORDER BY id ASC
		LIMIT $1
	`
	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []domain.Product
	for rows.Next() {
		var p domain.Product
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.StockQuantity, &p.UnitPrice, &p.Version, &p.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
