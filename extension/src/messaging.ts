import type { Detection, ExtractedProduct, HistoryEntry, ListingItem, QueueStats, Settings } from "./types";

export type Message =
  | { type: "PING" }
  | { type: "DETECT" }
  | { type: "EXTRACT_PRODUCT" }
  | { type: "COLLECT_LISTING"; autoScroll?: boolean }
  | {
      type: "LOGIN";
      baseUrl: string;
      email: string;
      password: string;
      deviceLabel: string;
      browser: string;
      totpCode?: string;
    }
  | { type: "LOGOUT" }
  | { type: "GET_AUTH" }
  | { type: "REFRESH_AUTH" }
  | { type: "START_QUEUE"; drafts: { url: string; title: string; product?: ExtractedProduct }[] }
  | { type: "QUEUE_STATUS" }
  | { type: "PAUSE_QUEUE" }
  | { type: "RESUME_QUEUE" }
  | { type: "CANCEL_QUEUE" }
  | { type: "SUBMIT_PRODUCT"; product: ExtractedProduct }
  | { type: "ENQUEUE_URLS"; urls: string[]; sourceId?: string }
  | { type: "GET_HISTORY" }
  | { type: "GET_SETTINGS" }
  | { type: "SAVE_SETTINGS"; settings: Settings }
  | { type: "LIST_TOKENS" }
  | { type: "REVOKE_TOKEN"; id: string }
  | { type: "OPEN_OPTIONS" };

export interface ContentDetectionResponse {
  ok: true;
  detection: Detection;
  url: string;
  title: string;
}

export interface ContentProductResponse {
  ok: true;
  product: ExtractedProduct;
  qualityScore: number;
}

export interface ContentListingResponse {
  ok: true;
  items: ListingItem[];
}

export interface ErrorResponse {
  ok: false;
  error: string;
  code?: string;
}

export interface QueueResponse {
  ok: true;
  stats: QueueStats;
}

export interface HistoryResponse {
  ok: true;
  history: HistoryEntry[];
}

export interface SettingsResponse {
  ok: true;
  settings: Settings;
}

export interface AuthResponse {
  ok: true;
  auth: import("./types").AuthState | null;
}

export interface SubmitResponse {
  ok: true;
  productId: string;
  created: boolean;
  qualityScore: number;
}

export interface EnqueueResponse {
  ok: true;
  sessionId: string;
  accepted: number;
}

export type AnyResponse =
  | ContentDetectionResponse
  | ContentProductResponse
  | ContentListingResponse
  | QueueResponse
  | HistoryResponse
  | SettingsResponse
  | AuthResponse
  | SubmitResponse
  | EnqueueResponse
  | ErrorResponse;
