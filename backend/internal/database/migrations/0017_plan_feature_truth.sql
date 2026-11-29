-- Plan catalogue truth pass.
--
-- The commercial plans must only advertise capabilities that exist in the
-- product. SSO/SAML was listed on Enterprise but is not implemented, and the
-- generic `scheduled_sync` label implied a per-source cron that does not exist.
-- Replace them with `auto_sync`, which is implemented (mapped products only,
-- plus the hourly watchlist refresh).
--
-- API access and image mirroring remain in the catalogue because both exist;
-- they are simply not plan-gated yet (tracked in TODO.md).

UPDATE plans
SET features = JSON_ARRAY(
  'chrome_extension', 'generic_connectors', 'all_connectors',
  'csv_export', 'json_export', 'api_access', 'auto_sync'
)
WHERE id = 'pro';

UPDATE plans
SET features = JSON_ARRAY(
  'chrome_extension', 'generic_connectors', 'all_connectors',
  'csv_export', 'json_export', 'api_access', 'auto_sync',
  'image_mirroring', 'pos_integration', 'priority_support'
)
WHERE id = 'business';

UPDATE plans
SET features = JSON_ARRAY(
  'chrome_extension', 'generic_connectors', 'all_connectors',
  'csv_export', 'json_export', 'api_access', 'auto_sync',
  'image_mirroring', 'pos_integration', 'priority_support',
  'dedicated_support', 'custom_connectors'
)
WHERE id = 'enterprise';
