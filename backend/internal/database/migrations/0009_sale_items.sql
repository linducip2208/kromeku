-- Sale line items (used for COGS and inventory movements on POS/marketplace sales).
CREATE TABLE IF NOT EXISTS sale_items (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  sale_id CHAR(26) NOT NULL,
  product_id CHAR(26) NULL,
  sku VARCHAR(190) NULL,
  title VARCHAR(300) NOT NULL,
  qty INT NOT NULL DEFAULT 1,
  unit_price DECIMAL(18,2) NOT NULL DEFAULT 0,
  unit_cost DECIMAL(18,2) NOT NULL DEFAULT 0,
  total DECIMAL(18,2) NOT NULL DEFAULT 0,
  KEY idx_sale_item (sale_id),
  CONSTRAINT fk_si_sale FOREIGN KEY (sale_id) REFERENCES sales(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
