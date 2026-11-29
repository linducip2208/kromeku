-- Shared fixed-window rate limit counters so brute-force protection survives
-- multiple API instances. Rows are short lived and purged by maintenance.
CREATE TABLE IF NOT EXISTS rate_limit_counters (
  bucket_key CHAR(64) NOT NULL,
  hits INT UNSIGNED NOT NULL,
  window_start DATETIME(3) NOT NULL,
  expires_at DATETIME(3) NOT NULL,
  PRIMARY KEY (bucket_key),
  KEY idx_rate_expiry (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
