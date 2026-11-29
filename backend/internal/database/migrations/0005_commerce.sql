-- Commerce management: stores, orders, purchases, sales, inventory, POS, expenses.
CREATE TABLE IF NOT EXISTS stores (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  name VARCHAR(160) NOT NULL,
  platform VARCHAR(40) NOT NULL DEFAULT 'custom',
  url VARCHAR(1000) NULL,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  timezone VARCHAR(64) NOT NULL DEFAULT 'Asia/Jakarta',
  status ENUM('active','paused','closed') NOT NULL DEFAULT 'active',
  source_id CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  KEY idx_store_tenant (tenant_id, created_at),
  CONSTRAINT fk_store_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS orders (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NOT NULL,
  order_no VARCHAR(120) NOT NULL,
  channel VARCHAR(40) NOT NULL DEFAULT 'direct',
  status ENUM('pending','paid','processing','shipped','completed','canceled','refunded') NOT NULL DEFAULT 'pending',
  customer_name VARCHAR(190) NULL,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  subtotal DECIMAL(18,2) NOT NULL DEFAULT 0,
  discount DECIMAL(18,2) NOT NULL DEFAULT 0,
  shipping_cost DECIMAL(18,2) NOT NULL DEFAULT 0,
  tax DECIMAL(18,2) NOT NULL DEFAULT 0,
  total DECIMAL(18,2) NOT NULL DEFAULT 0,
  cogs DECIMAL(18,2) NOT NULL DEFAULT 0,
  ordered_at DATETIME(3) NOT NULL,
  paid_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_order_no (tenant_id, store_id, order_no),
  KEY idx_order_tenant_date (tenant_id, ordered_at),
  CONSTRAINT fk_order_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_order_store FOREIGN KEY (store_id) REFERENCES stores(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS order_items (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  order_id CHAR(26) NOT NULL,
  product_id CHAR(26) NULL,
  sku VARCHAR(190) NULL,
  title VARCHAR(300) NOT NULL,
  qty INT NOT NULL DEFAULT 1,
  unit_price DECIMAL(18,2) NOT NULL DEFAULT 0,
  discount DECIMAL(18,2) NOT NULL DEFAULT 0,
  total DECIMAL(18,2) NOT NULL DEFAULT 0,
  cogs DECIMAL(18,2) NOT NULL DEFAULT 0,
  KEY idx_order_item (order_id),
  CONSTRAINT fk_oi_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS purchases (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NULL,
  purchase_no VARCHAR(120) NOT NULL,
  supplier VARCHAR(190) NULL,
  status ENUM('draft','ordered','received','canceled') NOT NULL DEFAULT 'draft',
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  subtotal DECIMAL(18,2) NOT NULL DEFAULT 0,
  shipping_cost DECIMAL(18,2) NOT NULL DEFAULT 0,
  tax DECIMAL(18,2) NOT NULL DEFAULT 0,
  total DECIMAL(18,2) NOT NULL DEFAULT 0,
  ordered_at DATETIME(3) NOT NULL,
  received_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_purchase_no (tenant_id, purchase_no),
  KEY idx_purchase_tenant_date (tenant_id, ordered_at),
  CONSTRAINT fk_purchase_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS purchase_items (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  purchase_id CHAR(26) NOT NULL,
  product_id CHAR(26) NULL,
  sku VARCHAR(190) NULL,
  title VARCHAR(300) NOT NULL,
  qty INT NOT NULL DEFAULT 1,
  unit_cost DECIMAL(18,2) NOT NULL DEFAULT 0,
  total DECIMAL(18,2) NOT NULL DEFAULT 0,
  KEY idx_purchase_item (purchase_id),
  CONSTRAINT fk_pi_purchase FOREIGN KEY (purchase_id) REFERENCES purchases(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS sales (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NOT NULL,
  channel VARCHAR(40) NOT NULL DEFAULT 'pos',
  reference VARCHAR(120) NULL,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  gross DECIMAL(18,2) NOT NULL DEFAULT 0,
  discount DECIMAL(18,2) NOT NULL DEFAULT 0,
  net DECIMAL(18,2) NOT NULL DEFAULT 0,
  cogs DECIMAL(18,2) NOT NULL DEFAULT 0,
  fees DECIMAL(18,2) NOT NULL DEFAULT 0,
  sold_at DATETIME(3) NOT NULL,
  created_at DATETIME(3) NOT NULL,
  KEY idx_sales_tenant_date (tenant_id, sold_at),
  CONSTRAINT fk_sales_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_sales_store FOREIGN KEY (store_id) REFERENCES stores(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS inventory_items (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NOT NULL,
  product_id CHAR(26) NULL,
  sku VARCHAR(190) NOT NULL,
  name VARCHAR(300) NOT NULL,
  on_hand INT NOT NULL DEFAULT 0,
  reserved INT NOT NULL DEFAULT 0,
  reorder_point INT NOT NULL DEFAULT 0,
  unit_cost DECIMAL(18,2) NOT NULL DEFAULT 0,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_inventory_sku (tenant_id, store_id, sku),
  KEY idx_inventory_tenant (tenant_id, updated_at),
  CONSTRAINT fk_inv_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_inv_store FOREIGN KEY (store_id) REFERENCES stores(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS inventory_movements (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  item_id CHAR(26) NOT NULL,
  type ENUM('in','out','adjustment','reserve','release') NOT NULL,
  qty INT NOT NULL,
  unit_cost DECIMAL(18,2) NOT NULL DEFAULT 0,
  reference VARCHAR(120) NULL,
  note VARCHAR(255) NULL,
  occurred_at DATETIME(3) NOT NULL,
  created_at DATETIME(3) NOT NULL,
  KEY idx_movement_item (item_id, occurred_at),
  KEY idx_movement_tenant (tenant_id, occurred_at),
  CONSTRAINT fk_mv_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_mv_item FOREIGN KEY (item_id) REFERENCES inventory_items(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS expenses (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NULL,
  category VARCHAR(80) NOT NULL,
  description VARCHAR(255) NULL,
  amount DECIMAL(18,2) NOT NULL DEFAULT 0,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  incurred_on DATE NOT NULL,
  created_at DATETIME(3) NOT NULL,
  KEY idx_expense_tenant_date (tenant_id, incurred_on),
  CONSTRAINT fk_expense_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS pos_integrations (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NULL,
  provider VARCHAR(60) NOT NULL,
  name VARCHAR(120) NOT NULL,
  base_url VARCHAR(500) NULL,
  api_key_encrypted VARBINARY(1024) NULL,
  status ENUM('disconnected','connected','error') NOT NULL DEFAULT 'disconnected',
  config JSON NULL,
  last_sync_at DATETIME(3) NULL,
  last_error TEXT NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  KEY idx_pos_tenant (tenant_id),
  CONSTRAINT fk_pos_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
