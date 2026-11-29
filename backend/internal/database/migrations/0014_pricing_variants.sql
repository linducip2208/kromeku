-- Pricing, variant publishing, price history and adapter health.

ALTER TABLE woocommerce_stores
  ADD COLUMN price_markup_pct DECIMAL(7,2) NOT NULL DEFAULT 0 AFTER default_status,
  ADD COLUMN price_rounding INT NOT NULL DEFAULT 0 AFTER price_markup_pct;

ALTER TABLE woocommerce_product_map
  ADD COLUMN remote_variation_map JSON NULL AFTER remote_url;

CREATE TABLE IF NOT EXISTS product_price_history (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  price DECIMAL(18,2) NULL,
  original_price DECIMAL(18,2) NULL,
  stock INT NULL,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  reason VARCHAR(32) NOT NULL DEFAULT 'change',
  captured_at DATETIME(3) NOT NULL,
  KEY idx_price_history_product (tenant_id, product_id, captured_at),
  CONSTRAINT fk_price_history_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS adapter_health (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  connector VARCHAR(40) NOT NULL,
  host VARCHAR(190) NOT NULL,
  successes BIGINT UNSIGNED NOT NULL DEFAULT 0,
  failures BIGINT UNSIGNED NOT NULL DEFAULT 0,
  last_success_at DATETIME(3) NULL,
  last_failure_at DATETIME(3) NULL,
  last_error_code VARCHAR(40) NULL,
  last_error VARCHAR(500) NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_adapter_health (tenant_id, connector, host),
  KEY idx_adapter_health_tenant (tenant_id, updated_at),
  CONSTRAINT fk_adapter_health_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
