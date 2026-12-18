-- Database Initialization Script for High-Complexity Distributed Microservices Benchmark System
-- Target databases: keycloak_db and app_db

-- 1. Create keycloak_db if not exists
SELECT 'CREATE DATABASE keycloak_db'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'keycloak_db')\gexec

-- 2. Create app_db if not exists
SELECT 'CREATE DATABASE app_db'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'app_db')\gexec

-- Connect to app_db
\c app_db;

-- 1. Master Inventory / Produk (High-contention hot rows)
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

CREATE TABLE IF NOT EXISTS products (
    id SERIAL PRIMARY KEY,
    sku VARCHAR(64) UNIQUE NOT NULL,
    name VARCHAR(128) NOT NULL,
    stock_quantity INT NOT NULL CHECK (stock_quantity >= 0),
    unit_price NUMERIC(12, 2) NOT NULL,
    version INT DEFAULT 1,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- 2. Orders Master
CREATE TABLE IF NOT EXISTS orders (
    id BIGSERIAL PRIMARY KEY,
    order_uuid UUID UNIQUE NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    total_amount NUMERIC(12, 2) NOT NULL,
    status VARCHAR(30) NOT NULL, -- PENDING, COMPLETED, FAILED, ASYNC_QUEUED
    hash_signature VARCHAR(128) NOT NULL, -- Hasil CPU-intensive compute / HMAC
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- 3. Order Line Items
CREATE TABLE IF NOT EXISTS order_items (
    id BIGSERIAL PRIMARY KEY,
    order_id BIGINT REFERENCES orders(id) ON DELETE CASCADE,
    product_id INT REFERENCES products(id),
    quantity INT NOT NULL,
    unit_price NUMERIC(12, 2) NOT NULL,
    subtotal NUMERIC(12, 2) NOT NULL
);

-- 4. Financial Audit & Stock Ledger (Append-only)
CREATE TABLE IF NOT EXISTS stock_audit_ledger (
    id BIGSERIAL PRIMARY KEY,
    product_id INT NOT NULL,
    order_id BIGINT NULL,
    delta INT NOT NULL,
    previous_stock INT NOT NULL,
    current_stock INT NOT NULL,
    recorded_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Indexes untuk query kompleks & join latency
CREATE INDEX IF NOT EXISTS idx_orders_user_created ON orders(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_order_items_product ON order_items(product_id);
CREATE INDEX IF NOT EXISTS idx_ledger_product ON stock_audit_ledger(product_id, recorded_at DESC);

-- Seeding 50 SKU Produk (termasuk 3 Hot SKUs SKU-0001, SKU-0002, SKU-0003 untuk memicu row lock contention)
INSERT INTO products (sku, name, stock_quantity, unit_price)
SELECT 
    'SKU-' || lpad(i::text, 4, '0'),
    'Product Item ' || i,
    500000,
    (10 + (random() * 90))::numeric(10,2)
FROM generate_series(1, 50) s(i)
ON CONFLICT (sku) DO NOTHING;

-- Seeding 30.000 riwayat transaksi awal untuk read-query yang berat
DO $$
BEGIN
    IF (SELECT COUNT(*) FROM orders) < 30000 THEN
        INSERT INTO orders (order_uuid, user_id, total_amount, status, hash_signature, created_at)
        SELECT 
            gen_random_uuid(),
            CASE WHEN (i % 5 = 0) THEN 'user-benchmark-alpha'
                 WHEN (i % 5 = 1) THEN 'user-benchmark-beta'
                 WHEN (i % 5 = 2) THEN 'user-benchmark-gamma'
                 WHEN (i % 5 = 3) THEN 'user-benchmark-delta'
                 ELSE 'system-benchmark' END,
            (20 + (random() * 500))::numeric(10,2),
            CASE WHEN (i % 10 = 0) THEN 'PENDING'
                 WHEN (i % 25 = 0) THEN 'FAILED'
                 ELSE 'COMPLETED' END,
            md5(random()::text),
            NOW() - (random() * interval '30 days')
        FROM generate_series(1, 30000) s(i);

        -- Seed matching order items and ledger for query join analysis
        INSERT INTO order_items (order_id, product_id, quantity, unit_price, subtotal)
        SELECT 
            o.id,
            ((o.id % 50) + 1)::int,
            ((o.id % 5) + 1)::int,
            25.50,
            (((o.id % 5) + 1) * 25.50)::numeric(10,2)
        FROM orders o
        WHERE o.id <= 30000;

        INSERT INTO stock_audit_ledger (product_id, order_id, delta, previous_stock, current_stock, recorded_at)
        SELECT 
            ((o.id % 50) + 1)::int,
            o.id,
            -(((o.id % 5) + 1)::int),
            500000,
            500000 - (((o.id % 5) + 1)::int),
            o.created_at
        FROM orders o
        WHERE o.id <= 30000;
    END IF;
END $$;
