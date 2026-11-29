-- Machine credentials and extraction sources.
CREATE TABLE IF NOT EXISTS api_keys (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  user_id CHAR(26) NOT NULL,
  name VARCHAR(120) NOT NULL,
  prefix VARCHAR(24) NOT NULL,
  key_hash CHAR(64) NOT NULL,
  scopes JSON NOT NULL,
  last_used_at DATETIME(3) NULL,
  expires_at DATETIME(3) NULL,
  revoked_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_api_prefix (prefix),
  KEY idx_api_tenant (tenant_id),
  CONSTRAINT fk_api_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS extension_tokens (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  user_id CHAR(26) NOT NULL,
  token_hash CHAR(64) NOT NULL,
  device_label VARCHAR(120) NOT NULL DEFAULT '',
  browser VARCHAR(120) NOT NULL DEFAULT '',
  scopes JSON NOT NULL,
  expires_at DATETIME(3) NOT NULL,
  last_seen_at DATETIME(3) NULL,
  revoked_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_ext_hash (token_hash),
  KEY idx_ext_tenant (tenant_id),
  CONSTRAINT fk_ext_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS sources (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  name VARCHAR(160) NOT NULL,
  connector VARCHAR(40) NOT NULL,
  base_url VARCHAR(500) NOT NULL,
  external_ref VARCHAR(190) NULL,
  status ENUM('active','paused','error') NOT NULL DEFAULT 'active',
  config JSON NULL,
  last_checked_at DATETIME(3) NULL,
  last_error TEXT NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_source_tenant_base (tenant_id, base_url, connector),
  KEY idx_source_tenant (tenant_id),
  CONSTRAINT fk_source_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
