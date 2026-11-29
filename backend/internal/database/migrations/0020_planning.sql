-- Planning: campaigns, scheduled publishing, tasks and the plan feature that
-- unlocks scheduling.
CREATE TABLE IF NOT EXISTS campaigns (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  name VARCHAR(160) NOT NULL,
  description VARCHAR(500) NOT NULL DEFAULT '',
  status ENUM('draft','active','completed','archived') NOT NULL DEFAULT 'draft',
  starts_on DATE NULL,
  ends_on DATE NULL,
  target_store_id CHAR(26) NULL,
  target_margin_pct DECIMAL(6,2) NULL,
  created_by CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  KEY idx_campaign_tenant (tenant_id, status, created_at),
  CONSTRAINT fk_campaign_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_campaign_store FOREIGN KEY (target_store_id) REFERENCES woocommerce_stores(id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS campaign_products (
  campaign_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  status ENUM('planned','ready','published','skipped') NOT NULL DEFAULT 'planned',
  target_price DECIMAL(18,2) NULL,
  note VARCHAR(255) NOT NULL DEFAULT '',
  added_at DATETIME(3) NOT NULL,
  PRIMARY KEY (campaign_id, product_id),
  KEY idx_campaign_product (product_id),
  CONSTRAINT fk_cp_campaign FOREIGN KEY (campaign_id) REFERENCES campaigns(id) ON DELETE CASCADE,
  CONSTRAINT fk_cp_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS publish_schedules (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  store_id CHAR(26) NOT NULL,
  campaign_id CHAR(26) NULL,
  run_at DATETIME(3) NOT NULL,
  status ENUM('scheduled','queued','done','failed','canceled') NOT NULL DEFAULT 'scheduled',
  attempts INT NOT NULL DEFAULT 0,
  last_error VARCHAR(500) NULL,
  created_by CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  KEY idx_schedule_due (status, run_at),
  KEY idx_schedule_tenant (tenant_id, run_at),
  CONSTRAINT fk_schedule_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_schedule_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE,
  CONSTRAINT fk_schedule_store FOREIGN KEY (store_id) REFERENCES woocommerce_stores(id) ON DELETE CASCADE,
  CONSTRAINT fk_schedule_campaign FOREIGN KEY (campaign_id) REFERENCES campaigns(id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS tasks (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  title VARCHAR(190) NOT NULL,
  description VARCHAR(500) NOT NULL DEFAULT '',
  entity_type VARCHAR(40) NOT NULL DEFAULT '',
  entity_id CHAR(26) NULL,
  assignee_id CHAR(26) NULL,
  due_at DATETIME(3) NULL,
  priority ENUM('low','normal','high') NOT NULL DEFAULT 'normal',
  status ENUM('open','done','canceled') NOT NULL DEFAULT 'open',
  created_by CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  KEY idx_task_tenant (tenant_id, status, due_at),
  CONSTRAINT fk_task_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_task_assignee FOREIGN KEY (assignee_id) REFERENCES users(id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

UPDATE plans SET features = JSON_ARRAY_APPEND(features, '$', 'publish_scheduling')
WHERE id IN ('pro','business','enterprise')
  AND NOT JSON_CONTAINS(features, '"publish_scheduling"');
