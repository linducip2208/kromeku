export type PageKind =
  | "product"
  | "listing"
  | "search"
  | "store"
  | "category"
  | "unsupported";

export type ExtractionMethod =
  | "jsonld"
  | "microdata"
  | "opengraph"
  | "embedded"
  | "dom"
  | "adapter"
  | "selectors";

export interface ProductImage {
  url: string;
  alt?: string;
  position: number;
}

export interface ProductVariant {
  external_id?: string;
  sku?: string;
  title?: string;
  price?: number;
  original_price?: number;
  stock?: number;
  attributes?: Record<string, string>;
}

/** Matches the backend domain.Product JSON contract exactly. */
export interface ExtractedProduct {
  title: string;
  url: string;
  description?: string;
  external_id?: string;
  sku?: string;
  price?: number;
  original_price?: number;
  currency?: string;
  stock?: number;
  stock_status?: string;
  images: ProductImage[];
  variants?: ProductVariant[];
  attributes?: Record<string, string>;
  category?: string;
  brand?: string;
  seller_name?: string;
  seller_url?: string;
  rating?: number;
  review_count?: number;
  sold_count?: number;
  shipping_info?: string;
  source_name?: string;
  connector: string;
  extraction_method: ExtractionMethod;
  extracted_at: string;
  source_id?: string;
  warnings?: string[];
}

export interface ListingItem {
  url: string;
  title: string;
  price?: number;
  currency?: string;
  image?: string;
  external_id?: string;
}

export interface Detection {
  kind: PageKind;
  adapter: string;
  adapterName: string;
  confidence: number;
  reasons: string[];
  productLinks: number;
  hasProductData: boolean;
  pagination: boolean;
  infiniteScroll: boolean;
  lazyImages: number;
}

export interface CustomRules {
  hosts: string[];
  selectors: {
    title?: string[];
    price?: string[];
    originalPrice?: string[];
    description?: string[];
    images?: string[];
    brand?: string[];
    category?: string[];
    seller?: string[];
    sku?: string[];
    stock?: string[];
    rating?: string[];
    reviewCount?: string[];
    soldCount?: string[];
    productLink?: string[];
  };
  currency?: string;
}

export interface AuthState {
  baseUrl: string;
  token: string;
  expiresAt: string;
  user: { id: string; email: string; name: string; role: string };
  tenant: { id: string; name: string; slug: string; plan: string };
  planId?: string;
  credits?: number;
  sources: { id: string; name: string; connector: string; base_url: string; status: string }[];
  connectors: { key: string; name: string; version: string }[];
  connectedAt: string;
}

export interface Settings {
  baseUrl: string;
  deviceLabel: string;
  autoScroll: boolean;
  submitMode: "direct" | "queue";
  defaultSourceId: string;
  customRules: CustomRules[];
}

export const DEFAULT_SETTINGS: Settings = {
  baseUrl: "http://localhost:8080",
  deviceLabel: "Chrome extension",
  autoScroll: false,
  submitMode: "direct",
  defaultSourceId: "",
  customRules: [],
};

export type QueueItemStatus = "pending" | "sending" | "sent" | "failed" | "skipped" | "canceled";

export interface QueueItem {
  id: string;
  url: string;
  title: string;
  product?: ExtractedProduct;
  status: QueueItemStatus;
  attempts: number;
  error?: string;
  productId?: string;
  updatedAt: string;
}

export interface QueueState {
  id: string;
  createdAt: string;
  mode: "direct" | "queue";
  paused: boolean;
  canceled: boolean;
  items: QueueItem[];
}

export interface QueueStats {
  total: number;
  pending: number;
  sent: number;
  failed: number;
  skipped: number;
  canceled: number;
  running: boolean;
  paused: boolean;
  done: boolean;
}

export interface SubmitResult {
  productId: string;
  created: boolean;
  qualityScore: number;
}

export interface ApiEnvelope<T> {
  data: T;
  error?: { code: string; message: string; details?: unknown };
  meta?: { request_id?: string };
}

export interface HistoryEntry {
  id: string;
  at: string;
  title: string;
  url: string;
  status: "sent" | "failed" | "skipped";
  productId?: string;
  error?: string;
}
