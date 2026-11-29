-- Universal product catalog and taxonomy.
CREATE TABLE IF NOT EXISTS categories (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  parent_id CHAR(26) NULL,
  name VARCHAR(190) NOT NULL,
  slug VARCHAR(190) NOT NULL,
  external_id VARCHAR(190) NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_category_slug (tenant_id, slug),
  KEY idx_category_parent (tenant_id, parent_id),
  CONSTRAINT fk_category_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS brands (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  name VARCHAR(190) NOT NULL,
  slug VARCHAR(190) NOT NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_brand_slug (tenant_id, slug),
  CONSTRAINT fk_brand_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS sellers (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  name VARCHAR(190) NOT NULL,
  url VARCHAR(1000) NULL,
  external_id VARCHAR(190) NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_seller_name (tenant_id, name),
  CONSTRAINT fk_seller_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS products (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  source_id CHAR(26) NULL,
  connector_key VARCHAR(40) NOT NULL DEFAULT 'generic',
  connector_version VARCHAR(20) NOT NULL DEFAULT '1.0.0',
  external_product_id VARCHAR(190) NULL,
  title VARCHAR(500) NOT NULL,
  slug VARCHAR(560) NOT NULL,
  description MEDIUMTEXT NULL,
  sku VARCHAR(190) NULL,
  brand_id CHAR(26) NULL,
  category_id CHAR(26) NULL,
  seller_id CHAR(26) NULL,
  price DECIMAL(18,2) NULL,
  original_price DECIMAL(18,2) NULL,
  currency CHAR(3) NOT NULL DEFAULT 'IDR',
  discount_pct DECIMAL(6,2) NULL,
  stock INT NULL,
  stock_status VARCHAR(32) NULL,
  rating DECIMAL(3,2) NULL,
  review_count INT NULL,
  sold_count INT NULL,
  shipping_info VARCHAR(255) NULL,
  extraction_method VARCHAR(32) NOT NULL DEFAULT 'generic',
  source_url VARCHAR(1000) NOT NULL,
  url_hash CHAR(64) NOT NULL,
  status ENUM('active','draft','archived') NOT NULL DEFAULT 'active',
  quality_score TINYINT UNSIGNED NOT NULL DEFAULT 0,
  duplicate_of_id CHAR(26) NULL,
  attributes JSON NULL,
  raw JSON NULL,
  last_synced_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  deleted_at DATETIME(3) NULL,
  UNIQUE KEY uq_product_url (tenant_id, url_hash),
  UNIQUE KEY uq_product_external (tenant_id, source_id, external_product_id),
  KEY idx_product_tenant_created (tenant_id, created_at),
  KEY idx_product_tenant_status (tenant_id, status),
  KEY idx_product_sku (tenant_id, sku),
  KEY idx_product_brand (tenant_id, brand_id),
  KEY idx_product_category (tenant_id, category_id),
  KEY idx_product_seller (tenant_id, seller_id),
  KEY idx_product_source (tenant_id, source_id),
  FULLTEXT KEY ft_product_text (title, description),
  CONSTRAINT fk_product_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
  CONSTRAINT fk_product_source FOREIGN KEY (source_id) REFERENCES sources(id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS product_images (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  url VARCHAR(1000) NOT NULL,
  url_hash CHAR(64) NOT NULL,
  position INT NOT NULL DEFAULT 0,
  alt VARCHAR(255) NULL,
  local_path VARCHAR(500) NULL,
  width INT NULL,
  height INT NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_image (product_id, url_hash),
  KEY idx_image_tenant (tenant_id),
  CONSTRAINT fk_image_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS product_variants (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  external_id VARCHAR(190) NULL,
  sku VARCHAR(190) NULL,
  title VARCHAR(300) NULL,
  price DECIMAL(18,2) NULL,
  original_price DECIMAL(18,2) NULL,
  stock INT NULL,
  attributes JSON NULL,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  KEY idx_variant_product (product_id),
  KEY idx_variant_tenant (tenant_id),
  CONSTRAINT fk_variant_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS product_attributes (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  name VARCHAR(190) NOT NULL,
  value VARCHAR(1000) NOT NULL,
  created_at DATETIME(3) NOT NULL,
  KEY idx_attr_product (product_id),
  CONSTRAINT fk_attr_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS product_history (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  change_type ENUM('created','updated','price','stock','status','deleted','synced','merge_candidate') NOT NULL,
  field VARCHAR(80) NULL,
  old_value TEXT NULL,
  new_value TEXT NULL,
  actor_id CHAR(26) NULL,
  actor_type VARCHAR(20) NOT NULL DEFAULT 'user',
  created_at DATETIME(3) NOT NULL,
  KEY idx_history_product (product_id, created_at),
  KEY idx_history_tenant (tenant_id, created_at),
  CONSTRAINT fk_history_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
