-- SaaS billing: tenants, users, subscriptions, invoices, payments, metering, credits.
ALTER TABLE tenants
  ADD COLUMN legal_name VARCHAR(190) NULL AFTER name,
  ADD COLUMN tax_id VARCHAR(60) NULL AFTER legal_name,
  ADD COLUMN phone VARCHAR(40) NULL AFTER tax_id,
  ADD COLUMN address VARCHAR(500) NULL AFTER phone,
  ADD COLUMN logo_url VARCHAR(500) NULL AFTER address,
  ADD COLUMN onboarding_step VARCHAR(40) NOT NULL DEFAULT 'registered' AFTER logo_url,
  ADD COLUMN onboarding_completed_at DATETIME(3) NULL AFTER onboarding_step,
  ADD COLUMN suspended_at DATETIME(3) NULL AFTER onboarding_completed_at,
  ADD COLUMN suspension_reason VARCHAR(255) NULL AFTER suspended_at;

ALTER TABLE users
  ADD COLUMN platform_admin TINYINT(1) NOT NULL DEFAULT 0 AFTER role,
  ADD COLUMN invited_by CHAR(26) NULL AFTER platform_admin;

ALTER TABLE subscriptions
  ADD COLUMN billing_interval ENUM('monthly','yearly') NOT NULL DEFAULT 'monthly' AFTER plan_id,
  ADD COLUMN grace_ends_at DATETIME(3) NULL AFTER current_period_end,
  ADD COLUMN cancel_at_period_end TINYINT(1) NOT NULL DEFAULT 0 AFTER grace_ends_at,
  ADD COLUMN scheduled_plan_id VARCHAR(32) NULL AFTER cancel_at_period_end,
  ADD COLUMN provider VARCHAR(40) NOT NULL DEFAULT 'manual' AFTER scheduled_plan_id,
  ADD COLUMN provider_ref VARCHAR(190) NULL AFTER provider,
  ADD CONSTRAINT fk_sub_plan FOREIGN KEY (plan_id) REFERENCES plans(id);

CREATE TABLE IF NOT EXISTS tenant_invitations (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  email VARCHAR(190) NOT NULL,
  role ENUM('admin','manager','analyst','viewer') NOT NULL DEFAULT 'analyst',
  token_hash CHAR(64) NOT NULL,
  invited_by CHAR(26) NULL,
  expires_at DATETIME(3) NOT NULL,
  accepted_at DATETIME(3) NULL,
  revoked_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_invite_token (token_hash),
  UNIQUE KEY uq_invite_email (tenant_id, email),
  KEY idx_invite_tenant (tenant_id),
  CONSTRAINT fk_invite_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS invoices (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  number VARCHAR(40) NOT NULL,
  status ENUM('draft','open','paid','void','uncollectible') NOT NULL DEFAULT 'open',
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  subtotal DECIMAL(18,2) NOT NULL DEFAULT 0,
  tax DECIMAL(18,2) NOT NULL DEFAULT 0,
  total DECIMAL(18,2) NOT NULL DEFAULT 0,
  description VARCHAR(255) NOT NULL DEFAULT '',
  plan_id VARCHAR(32) NULL,
  billing_interval ENUM('monthly','yearly') NOT NULL DEFAULT 'monthly',
  period_start DATE NULL,
  period_end DATE NULL,
  due_at DATETIME(3) NULL,
  issued_at DATETIME(3) NOT NULL,
  paid_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_invoice_number (number),
  KEY idx_invoice_tenant (tenant_id, created_at),
  CONSTRAINT fk_invoice_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS invoice_items (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  invoice_id CHAR(26) NOT NULL,
  description VARCHAR(255) NOT NULL,
  quantity INT NOT NULL DEFAULT 1,
  unit_price DECIMAL(18,2) NOT NULL DEFAULT 0,
  amount DECIMAL(18,2) NOT NULL DEFAULT 0,
  KEY idx_invoice_item (invoice_id),
  CONSTRAINT fk_ii_invoice FOREIGN KEY (invoice_id) REFERENCES invoices(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS payments (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  invoice_id CHAR(26) NOT NULL,
  provider VARCHAR(40) NOT NULL,
  provider_ref VARCHAR(190) NULL,
  method VARCHAR(40) NOT NULL DEFAULT 'bank_transfer',
  amount DECIMAL(18,2) NOT NULL DEFAULT 0,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  status ENUM('pending','succeeded','failed','refunded') NOT NULL DEFAULT 'pending',
  verified_at DATETIME(3) NULL,
  verified_by CHAR(26) NULL,
  evidence VARCHAR(255) NULL,
  raw JSON NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_payment_ref (provider, provider_ref),
  KEY idx_payment_tenant (tenant_id, created_at),
  KEY idx_payment_invoice (invoice_id),
  CONSTRAINT fk_payment_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_payment_invoice FOREIGN KEY (invoice_id) REFERENCES invoices(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS usage_counters (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  metric VARCHAR(40) NOT NULL,
  period_start DATE NOT NULL,
  period_end DATE NOT NULL,
  used BIGINT NOT NULL DEFAULT 0,
  limit_value BIGINT NOT NULL DEFAULT 0,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_usage (tenant_id, metric, period_start),
  KEY idx_usage_tenant (tenant_id, metric)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS usage_events (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  metric VARCHAR(40) NOT NULL,
  quantity BIGINT NOT NULL DEFAULT 1,
  reference VARCHAR(190) NULL,
  source VARCHAR(40) NOT NULL DEFAULT 'api',
  created_at DATETIME(3) NOT NULL,
  KEY idx_usage_event (tenant_id, metric, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS credit_accounts (
  tenant_id CHAR(26) NOT NULL PRIMARY KEY,
  balance BIGINT NOT NULL DEFAULT 0,
  lifetime_granted BIGINT NOT NULL DEFAULT 0,
  lifetime_used BIGINT NOT NULL DEFAULT 0,
  updated_at DATETIME(3) NOT NULL,
  CONSTRAINT fk_credit_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS credit_ledger (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  delta BIGINT NOT NULL,
  balance_after BIGINT NOT NULL,
  reason VARCHAR(60) NOT NULL,
  reference VARCHAR(190) NULL,
  actor_id CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL,
  KEY idx_credit_ledger (tenant_id, created_at),
  CONSTRAINT fk_credit_ledger_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS webhook_events (
  id CHAR(26) NOT NULL PRIMARY KEY,
  provider VARCHAR(40) NOT NULL,
  event_id VARCHAR(190) NOT NULL,
  signature_valid TINYINT(1) NOT NULL DEFAULT 0,
  payload JSON NULL,
  received_at DATETIME(3) NOT NULL,
  processed_at DATETIME(3) NULL,
  error VARCHAR(500) NULL,
  UNIQUE KEY uq_webhook_event (provider, event_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS platform_counters (
  name VARCHAR(40) NOT NULL PRIMARY KEY,
  value BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

INSERT INTO platform_counters (name, value) VALUES ('invoice', 0)
ON DUPLICATE KEY UPDATE name = VALUES(name);
