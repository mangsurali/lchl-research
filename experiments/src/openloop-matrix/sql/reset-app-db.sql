-- Open-loop matrix reset: return app_db to the seeded state before every run so runs are
-- independent (orders keep growing otherwise, and stock is consumed).
\set ON_ERROR_STOP on
CREATE INDEX IF NOT EXISTS idx_order_items_order_id ON order_items(order_id);
DELETE FROM stock_audit_ledger WHERE order_id > 30000 OR order_id IS NULL;
DELETE FROM order_items WHERE order_id > 30000;
DELETE FROM orders WHERE id > 30000;            -- order_items cascade
UPDATE products SET stock_quantity = 500000;
SELECT setval(pg_get_serial_sequence('orders','id'), 30000, true);
VACUUM ANALYZE;
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
SELECT pg_stat_statements_reset();
SELECT pg_stat_reset();
