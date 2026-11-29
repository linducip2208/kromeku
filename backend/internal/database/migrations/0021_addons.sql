-- One-time credit top-ups. A top-up is an ordinary invoice with no plan: once a
-- verified payment lands, the credits are granted to the tenant balance.
CREATE TABLE IF NOT EXISTS addons (
  id VARCHAR(32) NOT NULL PRIMARY KEY,
  name VARCHAR(80) NOT NULL,
  description VARCHAR(255) NOT NULL DEFAULT '',
  credits INT NOT NULL DEFAULT 0,
  price DECIMAL(18,2) NOT NULL DEFAULT 0,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  active TINYINT(1) NOT NULL DEFAULT 1,
  sort_order INT NOT NULL DEFAULT 0,
  created_at DATETIME(3) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS addon_purchases (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  invoice_id CHAR(26) NOT NULL,
  addon_id VARCHAR(32) NOT NULL,
  quantity INT NOT NULL DEFAULT 1,
  credits INT NOT NULL DEFAULT 0,
  unit_price DECIMAL(18,2) NOT NULL DEFAULT 0,
  amount DECIMAL(18,2) NOT NULL DEFAULT 0,
  status ENUM('pending','applied','refunded') NOT NULL DEFAULT 'pending',
  applied_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  KEY idx_addon_purchase_tenant (tenant_id, created_at),
  KEY idx_addon_purchase_invoice (invoice_id),
  CONSTRAINT fk_addon_purchase_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_addon_purchase_invoice FOREIGN KEY (invoice_id) REFERENCES invoices(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

INSERT INTO addons (id, name, description, credits, price, currency, active, sort_order, created_at)
VALUES
  ('credits_5k', 'Starter top-up', '5,000 extra scraping credits', 5000, 99000, 'IDR', 1, 1, UTC_TIMESTAMP(3)),
  ('credits_25k', 'Growth top-up', '25,000 extra scraping credits', 25000, 399000, 'IDR', 1, 2, UTC_TIMESTAMP(3)),
  ('credits_100k', 'Scale top-up', '100,000 extra scraping credits', 100000, 1299000, 'IDR', 1, 3, UTC_TIMESTAMP(3))
ON DUPLICATE KEY UPDATE
  name = VALUES(name), description = VALUES(description), credits = VALUES(credits),
  price = VALUES(price), currency = VALUES(currency), active = VALUES(active), sort_order = VALUES(sort_order);
