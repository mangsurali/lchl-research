package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/benchmark/backend/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AnalyticsRepo struct {
	pool *pgxpool.Pool
}

func NewAnalyticsRepo(pool *pgxpool.Pool) *AnalyticsRepo {
	return &AnalyticsRepo{pool: pool}
}

func (r *AnalyticsRepo) GenerateReport(ctx context.Context, days int) (*domain.AnalyticsReportResponse, error) {
	start := time.Now()

	// 1. Overall Summary
	summaryQuery := fmt.Sprintf(`
		SELECT 
			COUNT(id), 
			COALESCE(SUM(total_amount), 0), 
			COALESCE(AVG(total_amount), 0)
		FROM orders
		WHERE created_at >= NOW() - INTERVAL '%d days'
	`, days)

	var totalOrders int64
	var totalRevenue float64
	var avgOrderValue float64
	err := r.pool.QueryRow(ctx, summaryQuery).Scan(&totalOrders, &totalRevenue, &avgOrderValue)
	if err != nil {
		return nil, fmt.Errorf("failed to aggregate orders summary: %w", err)
	}

	// 2. Hourly Trend with Grouping
	hourlyQuery := fmt.Sprintf(`
		WITH hourly_stats AS (
			SELECT 
				date_trunc('hour', o.created_at) as hr,
				COUNT(o.id) as order_count,
				SUM(o.total_amount) as revenue
			FROM orders o
			WHERE o.created_at >= NOW() - INTERVAL '%d days'
			GROUP BY date_trunc('hour', o.created_at)
		)
		SELECT 
			to_char(hr, 'YYYY-MM-DD HH24:00:00') as hour_str,
			order_count,
			revenue
		FROM hourly_stats
		ORDER BY hr DESC
		LIMIT 24
	`, days)

	hourlyRows, err := r.pool.Query(ctx, hourlyQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to aggregate hourly stats: %w", err)
	}
	defer hourlyRows.Close()

	var hourlyTrends []domain.HourlyAggregate
	for hourlyRows.Next() {
		var h domain.HourlyAggregate
		if err := hourlyRows.Scan(&h.Hour, &h.OrderCount, &h.Revenue); err != nil {
			return nil, err
		}
		hourlyTrends = append(hourlyTrends, h)
	}

	// 3. Complex multi-table join with window functions (DENSE_RANK) across products, order_items, and orders
	topProductsQuery := fmt.Sprintf(`
		WITH product_aggregates AS (
			SELECT 
				p.id as product_id,
				p.sku,
				p.name,
				COALESCE(SUM(oi.quantity), 0) as total_sold,
				COALESCE(SUM(oi.subtotal), 0) as revenue,
				DENSE_RANK() OVER (ORDER BY COALESCE(SUM(oi.subtotal), 0) DESC) as sales_rank
			FROM products p
			JOIN order_items oi ON p.id = oi.product_id
			JOIN orders o ON oi.order_id = o.id
			WHERE o.created_at >= NOW() - INTERVAL '%d days'
			GROUP BY p.id, p.sku, p.name
		)
		SELECT product_id, sku, name, total_sold, revenue
		FROM product_aggregates
		WHERE sales_rank <= 10
		ORDER BY revenue DESC
	`, days)

	topRows, err := r.pool.Query(ctx, topProductsQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to aggregate top products: %w", err)
	}
	defer topRows.Close()

	var topProducts []domain.ProductSalesAggregate
	for topRows.Next() {
		var p domain.ProductSalesAggregate
		if err := topRows.Scan(&p.ProductID, &p.SKU, &p.Name, &p.TotalSold, &p.Revenue); err != nil {
			return nil, err
		}
		topProducts = append(topProducts, p)
	}

	queryDuration := time.Since(start).Seconds() * 1000.0

	return &domain.AnalyticsReportResponse{
		GeneratedAt:   time.Now().UTC(),
		DaysWindow:    days,
		TotalOrders:   totalOrders,
		TotalRevenue:  totalRevenue,
		AvgOrderValue: avgOrderValue,
		HourlyTrend:   hourlyTrends,
		TopProducts:   topProducts,
		QueryTimeMs:   queryDuration,
	}, nil
}
