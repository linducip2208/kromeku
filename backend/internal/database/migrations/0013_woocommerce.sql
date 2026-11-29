-- WooCommerce publishing: stores, product mappings, category mappings and
-- plan limits. Credentials are stored encrypted by the application.
CREATE TABLE IF NOT EXISTS woocommerce_stores (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  name VARCHAR(160) NOT NULL,
  base_url VARCHAR(500) NOT NULL,
  consumer_key VARCHAR(1024) NOT NULL,
  consumer_secret VARCHAR(2048) NOT NULL,
  status ENUM('active','paused') NOT NULL DEFAULT 'active',
  verify_ssl TINYINT(1) NOT NULL DEFAULT 1,
  api_version VARCHAR(20) NOT NULL DEFAULT 'wc/v3',
  sync_price TINYINT(1) NOT NULL DEFAULT 1,
  sync_stock TINYINT(1) NOT NULL DEFAULT 1,
  sync_description TINYINT(1) NOT NULL DEFAULT 0,
  sync_images TINYINT(1) NOT NULL DEFAULT 0,
  default_status ENUM('draft','publish','pending') NOT NULL DEFAULT 'draft',
  last_checked_at DATETIME(3) NULL,
  last_error VARCHAR(500) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_woo_store_name (tenant_id, name),
  KEY idx_woo_stores_tenant (tenant_id, created_at),
  CONSTRAINT fk_woo_store_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS woocommerce_product_map (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  remote_id BIGINT UNSIGNED NULL,
  remote_sku VARCHAR(190) NULL,
  remote_url VARCHAR(1000) NULL,
  status ENUM('pending','published','updated','failed') NOT NULL DEFAULT 'pending',
  last_synced_at DATETIME(3) NULL,
  last_error VARCHAR(500) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_woo_product (store_id, product_id),
  KEY idx_woo_map_tenant (tenant_id, status, updated_at),
  KEY idx_woo_map_product (tenant_id, product_id),
  CONSTRAINT fk_woo_map_store FOREIGN KEY (store_id) REFERENCES woocommerce_stores(id) ON DELETE CASCADE,
  CONSTRAINT fk_woo_map_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS woocommerce_category_map (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NOT NULL,
  source_category VARCHAR(190) NOT NULL,
  remote_category_id BIGINT UNSIGNED NOT NULL,
  remote_category_name VARCHAR(190) NOT NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_woo_category (store_id, source_category),
  KEY idx_woo_cat_tenant (tenant_id, store_id),
  CONSTRAINT fk_woo_cat_store FOREIGN KEY (store_id) REFERENCES woocommerce_stores(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

ALTER TABLE plans
  ADD COLUMN max_woocommerce_stores INT NOT NULL DEFAULT 1 AFTER max_sources;

UPDATE plans SET max_woocommerce_stores = CASE id
  WHEN 'free' THEN 1
  WHEN 'pro' THEN 3
  WHEN 'business' THEN 10
  WHEN 'enterprise' THEN 100
  ELSE max_woocommerce_stores END;
