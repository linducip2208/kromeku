-- Auto-sync mapped products after catalog changes, plus product watchlists.

ALTER TABLE woocommerce_stores
  ADD COLUMN auto_sync TINYINT(1) NOT NULL DEFAULT 0 AFTER price_rounding;

CREATE TABLE IF NOT EXISTS product_watches (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  interval_hours INT NOT NULL DEFAULT 24,
  enabled TINYINT(1) NOT NULL DEFAULT 1,
  last_checked_at DATETIME(3) NULL,
  last_price DECIMAL(18,2) NULL,
  last_stock INT NULL,
  last_notified_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_watch_product (tenant_id, product_id),
  KEY idx_watch_due (tenant_id, enabled, last_checked_at),
  CONSTRAINT fk_watch_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_watch_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
