-- Role management: per-tenant permission overrides for built-in roles and
-- per-store access for members.
--
-- `users.role` stays the stable role key (owner/admin/manager/analyst/viewer).
-- A tenant may tune what each non-owner role is allowed to do; when no row
-- exists the defaults compiled into the application apply. The owner role is
-- always full access and cannot be edited.
CREATE TABLE IF NOT EXISTS tenant_roles (
  tenant_id CHAR(26) NOT NULL,
  role_key VARCHAR(32) NOT NULL,
  name VARCHAR(80) NOT NULL,
  description VARCHAR(255) NOT NULL DEFAULT '',
  permissions JSON NOT NULL,
  updated_by CHAR(26) NULL,
  updated_at DATETIME(3) NOT NULL,
  PRIMARY KEY (tenant_id, role_key),
  CONSTRAINT fk_tenant_roles_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- Store scope: when a member has at least one row here, that member only sees
-- and publishes to the listed WooCommerce stores. Members with no rows keep
-- access to every store in the workspace (backwards compatible).
CREATE TABLE IF NOT EXISTS store_access (
  tenant_id CHAR(26) NOT NULL,
  store_id CHAR(26) NOT NULL,
  user_id CHAR(26) NOT NULL,
  level ENUM('view','publish','manage') NOT NULL DEFAULT 'view',
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  PRIMARY KEY (store_id, user_id),
  KEY idx_store_access_user (tenant_id, user_id),
  CONSTRAINT fk_store_access_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_store_access_store FOREIGN KEY (store_id) REFERENCES woocommerce_stores(id) ON DELETE CASCADE,
  CONSTRAINT fk_store_access_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
