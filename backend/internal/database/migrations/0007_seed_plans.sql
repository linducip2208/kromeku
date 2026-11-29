-- Seed the commercial plan catalogue: Free, Pro, Business, Enterprise.
-- Column additions live here (before the insert) so the seed can populate them.
ALTER TABLE plans
  ADD COLUMN tier ENUM('free','pro','business','enterprise') NOT NULL DEFAULT 'free' AFTER name,
  ADD COLUMN price_yearly DECIMAL(18,2) NOT NULL DEFAULT 0 AFTER price_monthly,
  ADD COLUMN max_jobs_per_month INT NOT NULL DEFAULT 500 AFTER max_products,
  ADD COLUMN monthly_credits INT NOT NULL DEFAULT 500 AFTER max_seats,
  ADD COLUMN max_concurrent_jobs INT NOT NULL DEFAULT 1 AFTER monthly_credits,
  ADD COLUMN api_rate_limit INT NOT NULL DEFAULT 10 AFTER max_concurrent_jobs,
  ADD COLUMN storage_mb INT NOT NULL DEFAULT 512 AFTER api_rate_limit,
  ADD COLUMN is_public TINYINT(1) NOT NULL DEFAULT 1 AFTER features,
  ADD COLUMN sort_order INT NOT NULL DEFAULT 0 AFTER is_public;

-- Idempotent: re-running the migration is safe.
INSERT INTO plans (id, name, tier, price_monthly, price_yearly, currency, max_products,
                   max_jobs_per_month, max_sources, max_seats, monthly_credits,
                   max_concurrent_jobs, api_rate_limit, storage_mb, features, is_public, sort_order, created_at)
VALUES
  ('free', 'Free', 'free', 0, 0, 'IDR', 100, 500, 1, 2, 500, 1, 10, 512,
   JSON_ARRAY('chrome_extension','generic_connectors','csv_export'), 1, 1, UTC_TIMESTAMP(3)),
  ('pro', 'Pro', 'pro', 199000, 1990000, 'IDR', 5000, 25000, 5, 5, 10000, 2, 30, 5120,
   JSON_ARRAY('chrome_extension','generic_connectors','all_connectors','csv_export','json_export','api_access','scheduled_sync'), 1, 2, UTC_TIMESTAMP(3)),
  ('business', 'Business', 'business', 799000, 7990000, 'IDR', 50000, 250000, 20, 20, 100000, 5, 100, 51200,
   JSON_ARRAY('chrome_extension','generic_connectors','all_connectors','csv_export','json_export','api_access','scheduled_sync','image_mirroring','pos_integration','priority_support'), 1, 3, UTC_TIMESTAMP(3)),
  ('enterprise', 'Enterprise', 'enterprise', 4999000, 49990000, 'IDR', 1000000, 5000000, 200, 100, 2000000, 20, 500, 512000,
   JSON_ARRAY('chrome_extension','generic_connectors','all_connectors','csv_export','json_export','api_access','scheduled_sync','image_mirroring','pos_integration','priority_support','sso','dedicated_support','custom_connectors'), 1, 4, UTC_TIMESTAMP(3))
ON DUPLICATE KEY UPDATE
  name = VALUES(name), tier = VALUES(tier), price_monthly = VALUES(price_monthly),
  price_yearly = VALUES(price_yearly), max_products = VALUES(max_products),
  max_jobs_per_month = VALUES(max_jobs_per_month), max_sources = VALUES(max_sources),
  max_seats = VALUES(max_seats), monthly_credits = VALUES(monthly_credits),
  max_concurrent_jobs = VALUES(max_concurrent_jobs), api_rate_limit = VALUES(api_rate_limit),
  storage_mb = VALUES(storage_mb), features = VALUES(features);
