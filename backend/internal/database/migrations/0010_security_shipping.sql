-- Two-factor authentication, recovery codes and shipping tracking.
ALTER TABLE users
  ADD COLUMN totp_secret VARBINARY(1024) NULL AFTER password_hash,
  ADD COLUMN totp_enabled TINYINT(1) NOT NULL DEFAULT 0 AFTER totp_secret;

CREATE TABLE IF NOT EXISTS user_recovery_codes (
  id CHAR(26) NOT NULL PRIMARY KEY,
  tenant_id CHAR(26) NOT NULL,
  user_id CHAR(26) NOT NULL,
  code_hash CHAR(64) NOT NULL,
  used_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL,
  UNIQUE KEY uq_recovery_hash (code_hash),
  KEY idx_recovery_user (user_id, used_at),
  CONSTRAINT fk_recovery_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

ALTER TABLE orders
  ADD COLUMN carrier VARCHAR(80) NULL AFTER customer_name,
  ADD COLUMN tracking_number VARCHAR(190) NULL AFTER carrier,
  ADD COLUMN tracking_url VARCHAR(500) NULL AFTER tracking_number,
  ADD COLUMN shipped_at DATETIME(3) NULL AFTER paid_at,
  ADD COLUMN delivered_at DATETIME(3) NULL AFTER shipped_at;
