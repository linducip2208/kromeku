-- Billing credits (money owed back to a tenant) are deliberately separate from
-- scraping credits. Proration on a mid-period upgrade grants the unused value
-- of the current period here, and the next invoice consumes it.
ALTER TABLE invoices
  ADD COLUMN credit_applied DECIMAL(18,2) NOT NULL DEFAULT 0 AFTER tax;

CREATE TABLE IF NOT EXISTS billing_credits (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  delta DECIMAL(18,2) NOT NULL,
  balance_after DECIMAL(18,2) NOT NULL,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  reason VARCHAR(60) NOT NULL,
  reference VARCHAR(190) NULL,
  actor_id CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL,
  KEY idx_billing_credit_tenant (tenant_id, created_at),
  CONSTRAINT fk_billing_credit_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS credit_notes (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  number VARCHAR(40) NOT NULL,
  invoice_id CHAR(26) NULL,
  amount DECIMAL(18,2) NOT NULL DEFAULT 0,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  reason VARCHAR(255) NOT NULL,
  status ENUM('open','applied','refunded','void') NOT NULL DEFAULT 'open',
  applied_invoice_id CHAR(26) NULL,
  applied_at DATETIME(3) NULL,
  created_by CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_credit_note_number (number),
  KEY idx_credit_note_tenant (tenant_id, created_at),
  CONSTRAINT fk_credit_note_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

INSERT INTO platform_counters (name, value) VALUES ('credit_note', 0)
ON DUPLICATE KEY UPDATE name = VALUES(name);
