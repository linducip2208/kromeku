-- Durable job queue and extraction sessions.
CREATE TABLE IF NOT EXISTS extraction_sessions (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  user_id CHAR(26) NULL,
  source_id CHAR(26) NULL,
  mode ENUM('single','listing','batch','api','import') NOT NULL DEFAULT 'single',
  status ENUM('pending','running','paused','completed','failed','canceled') NOT NULL DEFAULT 'pending',
  page_url VARCHAR(1000) NULL,
  total INT NOT NULL DEFAULT 0,
  succeeded INT NOT NULL DEFAULT 0,
  failed INT NOT NULL DEFAULT 0,
  started_at DATETIME(3) NULL,
  finished_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  KEY idx_session_tenant (tenant_id, created_at),
  CONSTRAINT fk_session_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS jobs (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  session_id CHAR(26) NULL,
  queue VARCHAR(32) NOT NULL DEFAULT 'default',
  type VARCHAR(48) NOT NULL,
  status ENUM('queued','running','succeeded','failed','dead','canceled') NOT NULL DEFAULT 'queued',
  payload JSON NOT NULL,
  result JSON NULL,
  priority INT NOT NULL DEFAULT 0,
  attempts INT NOT NULL DEFAULT 0,
  max_attempts INT NOT NULL DEFAULT 5,
  run_at DATETIME(3) NOT NULL,
  deadline_at DATETIME(3) NULL,
  locked_by VARCHAR(80) NULL,
  locked_at DATETIME(3) NULL,
  last_error TEXT NULL,
  idempotency_key VARCHAR(160) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  finished_at DATETIME(3) NULL,
  UNIQUE KEY uq_job_idem (tenant_id, type, idempotency_key),
  KEY idx_jobs_claim (queue, status, run_at),
  KEY idx_jobs_tenant (tenant_id, status),
  KEY idx_jobs_session (session_id),
  CONSTRAINT fk_job_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS idempotency_keys (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  idem_key VARCHAR(160) NOT NULL,
  method VARCHAR(8) NOT NULL,
  path VARCHAR(255) NOT NULL,
  request_hash CHAR(64) NOT NULL,
  status INT NOT NULL DEFAULT 0,
  response MEDIUMTEXT NULL,
  created_at DATETIME(3) NOT NULL,
  expires_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_idem (tenant_id, idem_key, method, path),
  KEY idx_idem_expiry (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
