export interface User {
  id: string;
  email: string;
  name: string;
  role: string;
  platform_admin: boolean;
  status: string;
  totp_enabled?: boolean;
  email_verified?: boolean;
  last_login_at?: string;
  created_at: string;
}

export interface Tenant {
  id: string;
  name: string;
  slug: string;
  legal_name?: string;
  tax_id?: string;
  phone?: string;
  address?: string;
  logo_url?: string;
  plan: string;
  status: string;
  currency: string;
  timezone: string;
  onboarding_step: string;
  onboarding_completed_at?: string;
  created_at: string;
}

export interface Entitlements {
  tenant_id: string;
  plan_id: string;
  plan_name: string;
  tier: string;
  status: string;
  billing_interval: string;
  max_products: number;
  max_jobs_per_month: number;
  max_sources: number;
  max_seats: number;
  monthly_credits: number;
  max_concurrent_jobs: number;
  api_rate_limit: number;
  storage_mb: number;
  features: string[];
  trial_ends_at?: string;
  current_period_end?: string;
  grace_ends_at?: string;
  in_grace: boolean;
  suspended: boolean;
}

export interface Session {
  access_token: string;
  token_type: string;
  expires_in: number;
  refresh_token?: string;
  user: User;
  tenant: Tenant;
  entitlements: Entitlements;
  permissions?: string[];
}

export interface PermissionDef {
  key: string;
  group: string;
  label: string;
  description: string;
}

export interface RoleDef {
  key: string;
  name: string;
  description: string;
  permissions: string[];
  is_system: boolean;
  editable: boolean;
  members: number;
}

export interface Meta {
  request_id?: string;
  pagination?: { page: number; per_page: number; total: number; total_pages: number };
}

export interface Envelope<T> {
  data: T;
  meta?: Meta;
  error?: { code: string; message: string; details?: unknown; request_id?: string };
}

export interface ProductImage {
  id: string;
  url: string;
  alt?: string;
  position: number;
  local_path?: string;
}

export interface Variant {
  id: string;
  external_id?: string;
  sku?: string;
  title?: string;
  price?: number;
  original_price?: number;
  stock?: number;
  attributes?: Record<string, string>;
}

export interface Product {
  id: string;
  tenant_id: string;
  source_id?: string;
  source_name?: string;
  connector: string;
  connector_version: string;
  external_id?: string;
  title: string;
  slug: string;
  description?: string;
  sku?: string;
  brand_id?: string;
  brand?: string;
  category_id?: string;
  category?: string;
  seller_id?: string;
  seller?: string;
  price?: number;
  original_price?: number;
  currency: string;
  discount_pct?: number;
  stock?: number;
  stock_status?: string;
  rating?: number;
  review_count?: number;
  sold_count?: number;
  shipping_info?: string;
  extraction_method: string;
  source_url: string;
  status: string;
  quality_score: number;
  duplicate_of_id?: string;
  attributes?: Record<string, string>;
  last_synced_at?: string;
  created_at: string;
  updated_at: string;
  images: ProductImage[];
  image_count?: number;
  variants?: Variant[];
  cover_image?: string;
  deleted_at?: string;
}

export interface HistoryEntry {
  id: string;
  change_type: string;
  field?: string;
  old_value?: string;
  new_value?: string;
  actor_id?: string;
  actor_type: string;
  created_at: string;
}

export interface Source {
  id: string;
  name: string;
  connector: string;
  base_url: string;
  external_ref?: string;
  status: string;
  config?: unknown;
  last_checked_at?: string;
  last_error?: string;
  product_count: number;
  created_at: string;
}

export interface ConnectorInfo {
  key: string;
  name: string;
  version: string;
  priority: number;
  built_in: boolean;
  capabilities: string[];
}

export interface ExtractionSession {
  id: string;
  tenant_id: string;
  user_id?: string;
  source_id?: string;
  mode: string;
  status: string;
  page_url?: string;
  total: number;
  succeeded: number;
  failed: number;
  started_at?: string;
  finished_at?: string;
  created_at: string;
  updated_at: string;
}

export interface Job {
  id: string;
  tenant_id: string;
  session_id?: string;
  queue: string;
  type: string;
  status: string;
  payload?: unknown;
  result?: unknown;
  priority: number;
  attempts: number;
  max_attempts: number;
  run_at: string;
  last_error?: string;
  idempotency_key?: string;
  created_at: string;
  updated_at: string;
  finished_at?: string;
}

export interface JobStats {
  queued: number;
  running: number;
  succeeded: number;
  failed: number;
  dead: number;
  canceled: number;
  oldest_queued_seconds: number;
}

export interface Store {
  id: string;
  name: string;
  platform: string;
  url?: string;
  currency: string;
  timezone: string;
  status: string;
  source_id?: string;
  created_at: string;
  updated_at: string;
}

export interface Order {
  id: string;
  store_id: string;
  store_name?: string;
  order_no: string;
  channel: string;
  status: string;
  customer_name?: string;
  carrier?: string;
  tracking_number?: string;
  tracking_url?: string;
  currency: string;
  subtotal: number;
  discount: number;
  shipping_cost: number;
  tax: number;
  total: number;
  cogs: number;
  ordered_at: string;
  paid_at?: string;
  shipped_at?: string;
  delivered_at?: string;
  created_at: string;
  items?: OrderItem[];
}

export interface OrderItem {
  id?: string;
  product_id?: string;
  sku?: string;
  title: string;
  qty: number;
  unit_price: number;
  discount: number;
  total?: number;
  cogs?: number;
}

export interface Purchase {
  id: string;
  store_id?: string;
  purchase_no: string;
  supplier?: string;
  status: string;
  currency: string;
  subtotal: number;
  shipping_cost: number;
  tax: number;
  total: number;
  ordered_at: string;
  received_at?: string;
  created_at: string;
  items?: PurchaseItem[];
}

export interface PurchaseItem {
  product_id?: string;
  sku?: string;
  title: string;
  qty: number;
  unit_cost: number;
}

export interface Sale {
  id: string;
  store_id: string;
  store_name?: string;
  channel: string;
  reference?: string;
  currency: string;
  gross: number;
  discount: number;
  net: number;
  cogs: number;
  fees: number;
  sold_at: string;
  created_at: string;
  items?: SaleItem[];
}

export interface SaleItem {
  product_id?: string;
  sku?: string;
  title: string;
  qty: number;
  unit_price: number;
  unit_cost: number;
}

export interface InventoryItem {
  id: string;
  store_id: string;
  store_name?: string;
  product_id?: string;
  sku: string;
  name: string;
  on_hand: number;
  reserved: number;
  reorder_point: number;
  unit_cost: number;
  available: number;
  low_stock: boolean;
  updated_at: string;
}

export interface Movement {
  id: string;
  item_id: string;
  sku?: string;
  type: string;
  qty: number;
  unit_cost: number;
  reference?: string;
  note?: string;
  occurred_at: string;
}

export interface Expense {
  id: string;
  store_id?: string;
  category: string;
  description?: string;
  amount: number;
  currency: string;
  incurred_on: string;
  created_at: string;
}

export interface POSIntegration {
  id: string;
  store_id?: string;
  provider: string;
  name: string;
  base_url?: string;
  status: string;
  has_api_key: boolean;
  config?: unknown;
  last_sync_at?: string;
  last_error?: string;
  created_at: string;
}

export interface PnL {
  from: string;
  to: string;
  revenue: number;
  cogs: number;
  gross_profit: number;
  fees: number;
  expenses: number;
  net_profit: number;
  margin_pct: number;
  orders: number;
  series: { date: string; revenue: number; cogs: number; expenses: number; profit: number }[];
  expenses_by_category: { key: string; total: number }[];
}

export interface ImportRecord {
  id: string;
  format: string;
  status: string;
  file_name: string;
  total_rows: number;
  imported: number;
  skipped: number;
  failed: number;
  errors?: { row: number; message: string }[];
  created_at: string;
  finished_at?: string;
}

export interface ExportRecord {
  id: string;
  format: string;
  status: string;
  row_count: number;
  file_size: number;
  error?: string;
  expires_at?: string;
  created_at: string;
  finished_at?: string;
}

export interface Plan {
  id: string;
  name: string;
  tier: string;
  price_monthly: number;
  price_yearly: number;
  currency: string;
  max_products: number;
  max_jobs_per_month: number;
  max_sources: number;
  max_woocommerce_stores: number;
  max_seats: number;
  monthly_credits: number;
  max_concurrent_jobs: number;
  api_rate_limit: number;
  storage_mb: number;
  features: string[];
  is_public: boolean;
}

export interface SubscriptionView {
  id: string;
  plan_id: string;
  plan_name: string;
  status: string;
  billing_interval: string;
  seats: number;
  current_period_start: string;
  current_period_end: string;
  trial_ends_at?: string;
  grace_ends_at?: string;
  cancel_at_period_end: boolean;
  scheduled_plan_id?: string;
  provider: string;
}

export interface Invoice {
  id: string;
  tenant_id: string;
  number: string;
  status: string;
  currency: string;
  subtotal: number;
  tax: number;
  credit_applied?: number;
  total: number;
  description: string;
  plan_id?: string;
  billing_interval: string;
  period_start?: string;
  period_end?: string;
  due_at?: string;
  issued_at: string;
  paid_at?: string;
  items?: { id: string; description: string; quantity: number; unit_price: number; amount: number }[];
  payments?: Payment[];
}

export interface Payment {
  id: string;
  invoice_id: string;
  invoice_number?: string;
  provider: string;
  provider_ref?: string;
  method: string;
  amount: number;
  currency: string;
  status: string;
  verified_at?: string;
  evidence?: string;
  created_at: string;
}

export interface CheckoutResult {
  invoice?: Invoice;
  payment?: Payment;
  checkout?: {
    provider: string;
    provider_ref: string;
    status: string;
    redirect_url?: string;
    token?: string;
    instructions?: Record<string, string>;
  };
  scheduled: boolean;
  message?: string;
}

export interface UsageSummary {
  period_start: string;
  period_end: string;
  plan: Entitlements;
  credits_balance: number;
  credits_used_period?: number;
  credits_granted_period?: number;
  products: { used: number; limit: number };
  metrics: Record<string, { used: number; limit: number }>;
  storage_bytes: number;
  storage_limit: number;
}

export interface CreditEntry {
  id: string;
  delta: number;
  balance_after: number;
  reason: string;
  reference?: string;
  created_at: string;
}

export interface BillingPreview {
  current_plan_id: string;
  current_plan_name: string;
  target_plan_id: string;
  target_plan_name: string;
  interval: string;
  direction: string;
  immediate: boolean;
  effective_at: string;
  current_period_end?: string;
  days_remaining: number;
  subtotal: number;
  unused_amount: number;
  available_credit: number;
  credit_applied: number;
  tax: number;
  total: number;
  currency: string;
  message: string;
}

export interface BillingCreditEntry {
  id: string;
  delta: number;
  balance_after: number;
  currency: string;
  reason: string;
  reference?: string;
  created_at: string;
}

export interface CreditNote {
  id: string;
  tenant_id: string;
  number: string;
  invoice_id?: string;
  amount: number;
  currency: string;
  reason: string;
  status: string;
  applied_invoice_id?: string;
  applied_at?: string;
  created_at: string;
}

export interface ApiKey {
  id: string;
  name: string;
  prefix: string;
  scopes: string[];
  last_used_at?: string;
  expires_at?: string;
  revoked_at?: string;
  created_at: string;
}

export interface NotificationItem {
  id: string;
  kind: string;
  title: string;
  body?: string;
  level: string;
  read_at?: string;
  created_at: string;
}

export interface AuditEntry {
  id: string;
  user_id?: string;
  actor_type: string;
  action: string;
  entity_type: string;
  entity_id: string;
  ip: string;
  meta?: unknown;
  created_at: string;
}

export interface ExtensionToken {
  id: string;
  device_label: string;
  browser: string;
  created_at: string;
  expires_at: string;
  last_seen_at?: string;
  revoked_at?: string;
}

export interface Overview {
  products: number;
  products_last_7d: number;
  active_products: number;
  avg_quality: number;
  low_quality: number;
  avg_price?: number;
  sources: number;
  stores: number;
  extractions_30d: number;
  extraction_succeeded_30d: number;
  extraction_failed_30d: number;
  credits_balance: number;
  credits_used_30d: number;
  daily_added: { date: string; count: number }[];
  by_source: { key: string; label: string; count: number; value?: number }[];
  by_connector: { key: string; label: string; count: number; value?: number }[];
  orders_30d: number;
  revenue_30d: number;
  low_stock_items: number;
  open_jobs: number;
}

export interface ProductStats {
  total: number;
  active: number;
  archived: number;
  drafts: number;
  avg_quality: number;
  avg_price?: number;
  low_quality: number;
  added_last_7d: number;
  with_images: number;
  by_source: { key: string; label: string; count: number; avg_price?: number }[];
  by_connector: { key: string; label: string; count: number; avg_price?: number }[];
}

export interface PlatformStats {
  tenants: number;
  active_tenants: number;
  suspended_tenants: number;
  new_tenants_30d: number;
  mrr: number;
  arr: number;
  paid_invoices: number;
  open_invoices: number;
  outstanding_amount: number;
  revenue_by_month: { month: string; revenue: number }[];
  plan_mix: { plan_id: string; plan: string; count: number; mrr: number }[];
  usage_this_month: Record<string, number>;
  jobs?: JobStats;
  products: number;
  users: number;
}

export interface PlatformTenant {
  id: string;
  name: string;
  slug: string;
  plan: string;
  plan_name: string;
  status: string;
  subscription_status: string;
  billing_interval: string;
  current_period_end?: string;
  mrr: number;
  products: number;
  users: number;
  credits: number;
  created_at: string;
  suspended_at?: string;
  suspension_reason?: string;
}

export interface SettingsMap {
  settings: Record<string, unknown>;
  defaults?: Record<string, unknown>;
}

export interface WooStore {
  id: string;
  name: string;
  base_url: string;
  status: string;
  verify_ssl: boolean;
  api_version: string;
  sync_price: boolean;
  sync_stock: boolean;
  sync_description: boolean;
  sync_images: boolean;
  default_status: string;
  price_markup_pct: number;
  price_rounding: number;
  auto_sync: boolean;
  credentials_set: boolean;
  last_checked_at?: string;
  last_error?: string;
  created_at: string;
  updated_at: string;
}

export interface WooProductMap {
  id: string;
  store_id: string;
  store_name?: string;
  product_id: string;
  product_title?: string;
  remote_id?: number;
  remote_sku?: string;
  remote_url?: string;
  status: string;
  last_synced_at?: string;
  last_error?: string;
  created_at: string;
  updated_at: string;
}

export interface WooCategory {
  id: number;
  name: string;
  slug: string;
}

export interface WooCategoryMap {
  id: string;
  store_id: string;
  source_category: string;
  remote_category_id: number;
  remote_category_name: string;
  created_at: string;
  updated_at: string;
}

export interface WooStats {
  stores: number;
  published: number;
  failed: number;
  pending: number;
  by_status: Record<string, number>;
}

export interface WooPreflight {
  store_id: string;
  product_id: string;
  title: string;
  ready: boolean;
  variable: boolean;
  variant_count: number;
  errors?: string[];
  warnings?: string[];
}

export interface WooSuggestion {
  id: number;
  name: string;
  slug: string;
  score: number;
}

export interface WooDiff {
  store_id: string;
  product_id: string;
  title: string;
  published: boolean;
  remote_id?: number;
  remote_url?: string;
  local_price?: number;
  remote_regular_price?: number;
  remote_sale_price?: number;
  local_stock?: number;
  remote_stock?: number;
  remote_status?: string;
  changes: string[];
  error?: string;
}

export interface Watch {
  product_id: string;
  product_title?: string;
  product_url?: string;
  interval_hours: number;
  enabled: boolean;
  last_checked_at?: string;
  last_price?: number;
  last_stock?: number;
  last_notified_at?: string;
  created_at: string;
}

export interface PricePoint {
  price?: number;
  original_price?: number;
  stock?: number;
  currency: string;
  reason: string;
  captured_at: string;
}

export interface ReviewItem {
  product: Product;
  issues: string[];
}

export interface AdapterHealth {
  connector: string;
  host: string;
  successes: number;
  failures: number;
  success_rate: number;
  last_success_at?: string;
  last_failure_at?: string;
  last_error_code?: string;
  last_error?: string;
  updated_at: string;
}

export interface Paginated<T> {
  data: T[];
  meta?: Meta;
}

export interface PlanningSummary {
  scheduled: number;
  open_tasks: number;
  overdue_tasks: number;
  active_campaigns: number;
}

export interface PublishSchedule {
  id: string;
  product_id: string;
  product_title: string;
  store_id: string;
  store_name: string;
  campaign_id?: string;
  campaign_name?: string;
  run_at: string;
  status: string;
  attempts: number;
  last_error?: string;
  created_at: string;
}

export interface CampaignItem {
  campaign_id?: string;
  product_id: string;
  title: string;
  price: number;
  currency: string;
  status: string;
  target_price?: number;
  note: string;
}

export interface Campaign {
  id: string;
  name: string;
  description: string;
  status: string;
  starts_on?: string;
  ends_on?: string;
  target_store_id?: string;
  target_margin_pct: number;
  product_count: number;
  published_count: number;
  created_at: string;
  updated_at: string;
  products?: CampaignItem[];
}

export interface PlanningTask {
  id: string;
  title: string;
  description: string;
  entity_type?: string;
  entity_id?: string;
  assignee_id?: string;
  assignee?: string;
  due_at?: string;
  priority: string;
  status: string;
  created_at: string;
  updated_at: string;
}

export interface Addon {
  id: string;
  name: string;
  description: string;
  credits: number;
  price: number;
  currency: string;
}
