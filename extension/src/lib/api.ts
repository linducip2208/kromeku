import type { ApiEnvelope, AuthState, ExtractedProduct, SubmitResult } from "../types";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly retryable: boolean,
    readonly details?: unknown,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export class AuthError extends ApiError {
  constructor(message = "Your extension session expired. Sign in again.") {
    super(401, "unauthorized", message, false);
    this.name = "AuthError";
  }
}

export function normalizeBaseUrl(raw: string): string {
  let value = raw.trim();
  if (!value) throw new Error("API base URL is required");
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value) && !/^https?:\/\//i.test(value)) {
    throw new Error("Only http(s) API URLs are supported");
  }
  if (!/^https?:\/\//i.test(value)) value = `http://${value}`;
  const url = new URL(value);
  if (!/^https?:$/.test(url.protocol)) throw new Error("Only http(s) API URLs are supported");
  return url.toString().replace(/\/+$/, "");
}

type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

export interface ApiOptions {
  fetchImpl?: FetchLike;
  sleep?: (ms: number) => Promise<void>;
  timeoutMs?: number;
  maxRetries?: number;
}

const defaultSleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export interface MeData {
  user: AuthState["user"];
  tenant: AuthState["tenant"];
  entitlements?: { plan_id?: string };
  credits_balance?: number;
  sources?: AuthState["sources"];
  connectors?: { key: string; name: string; version: string }[];
}

export class ApiClient {
  readonly baseUrl: string;
  private readonly fetchImpl: FetchLike;
  private readonly sleep: (ms: number) => Promise<void>;
  private readonly timeoutMs: number;
  private readonly maxRetries: number;

  constructor(
    baseUrl: string,
    private token: string = "",
    options: ApiOptions = {},
  ) {
    this.baseUrl = normalizeBaseUrl(baseUrl);
    this.fetchImpl = options.fetchImpl ?? ((input, init) => fetch(input, init));
    this.sleep = options.sleep ?? defaultSleep;
    this.timeoutMs = options.timeoutMs ?? 30_000;
    this.maxRetries = options.maxRetries ?? 3;
  }

  setToken(token: string): void {
    this.token = token;
  }

  private async request<T>(
    method: string,
    path: string,
    body?: unknown,
    opts: { retry?: boolean; idempotencyKey?: string } = {},
  ): Promise<T> {
    const retry = opts.retry ?? true;
    let attempt = 0;
    let lastError: unknown;
    while (attempt <= (retry ? this.maxRetries : 0)) {
      try {
        return await this.once<T>(method, path, body, opts.idempotencyKey);
      } catch (err) {
        lastError = err;
        const apiErr = err instanceof ApiError ? err : undefined;
        const retryable = apiErr ? apiErr.retryable : true;
        if (!retry || !retryable || attempt >= this.maxRetries) throw err;
        const delay = Math.min(8000, 400 * 2 ** attempt) + Math.floor(Math.random() * 250);
        await this.sleep(delay);
        attempt++;
      }
    }
    throw lastError instanceof Error ? lastError : new Error("Request failed");
  }

  private async once<T>(method: string, path: string, body?: unknown, idempotencyKey?: string): Promise<T> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    try {
      const headers: Record<string, string> = { Accept: "application/json" };
      if (body !== undefined) headers["Content-Type"] = "application/json";
      if (this.token) headers.Authorization = `Bearer ${this.token}`;
      if (idempotencyKey) headers["Idempotency-Key"] = idempotencyKey;
      const res = await this.fetchImpl(`${this.baseUrl}${path}`, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
        signal: controller.signal,
      });
      const text = await res.text();
      let envelope: ApiEnvelope<T> | undefined;
      if (text) {
        try {
          envelope = JSON.parse(text) as ApiEnvelope<T>;
        } catch {
          envelope = undefined;
        }
      }
      if (!res.ok) {
        const info = envelope?.error;
        const retryable = res.status === 429 || res.status >= 500;
        if (res.status === 401 && this.token) throw new AuthError(info?.message);
        throw new ApiError(
          res.status,
          info?.code ?? `http_${res.status}`,
          info?.message ?? `Request failed (${res.status})`,
          retryable,
          info?.details,
        );
      }
      if (!envelope || envelope.data === undefined) {
        throw new ApiError(res.status, "invalid_response", "The server returned an unexpected response", false);
      }
      return envelope.data;
    } catch (err) {
      if (err instanceof ApiError) throw err;
      if (err instanceof DOMException && err.name === "AbortError") {
        throw new ApiError(0, "timeout", "The server did not respond in time", true);
      }
      throw new ApiError(0, "network_error", "Could not reach the Universal Scraper API", true);
    } finally {
      clearTimeout(timer);
    }
  }

  async login(email: string, password: string, deviceLabel: string, browser: string, totpCode = ""): Promise<AuthState> {
    const data = await this.request<{
      token: string;
      expires_at: string;
      user: AuthState["user"];
      tenant: AuthState["tenant"];
      entitlements?: { plan_id?: string };
      credits_balance?: number;
      sources?: AuthState["sources"];
      connectors?: { key: string; name: string; version: string }[];
    }>(
      "POST",
      "/api/v1/extension/sessions",
      { email, password, device_label: deviceLabel, browser, ...(totpCode ? { totp_code: totpCode } : {}) },
      { retry: false },
    );
    this.token = data.token;
    return {
      baseUrl: this.baseUrl,
      token: data.token,
      expiresAt: data.expires_at,
      user: data.user,
      tenant: data.tenant,
      planId: data.entitlements?.plan_id,
      credits: data.credits_balance,
      sources: data.sources ?? [],
      connectors: data.connectors ?? [],
      connectedAt: new Date().toISOString(),
    };
  }

  async me(): Promise<MeData> {
    return this.request<MeData>("GET", "/api/v1/extension/me");
  }

  async submitProduct(
    product: ExtractedProduct,
    idempotencyKey: string,
  ): Promise<SubmitResult> {
    const data = await this.request<{
      product: { id: string; quality_score?: number };
      created: boolean;
      quality_score?: number;
      duplicate_of?: string | null;
    }>("POST", "/api/v1/products", product, { idempotencyKey });
    return {
      productId: data.product.id,
      created: data.created,
      qualityScore: data.quality_score ?? data.product.quality_score ?? 0,
    };
  }

  async enqueueUrls(urls: string[], sourceId?: string): Promise<{ sessionId: string; accepted: number }> {
    const data = await this.request<{ session: { id: string; total: number }; jobs: unknown[] }>(
      "POST",
      "/api/v1/extractions/batch",
      { urls, ...(sourceId ? { source_id: sourceId } : {}) },
    );
    return { sessionId: data.session.id, accepted: data.jobs.length };
  }

  async heartbeat(pageUrl: string, state: string): Promise<void> {
    await this.request("POST", "/api/v1/extension/heartbeat", { page_url: pageUrl, state }, { retry: false });
  }

  async logout(): Promise<void> {
    try {
      await this.request("POST", "/api/v1/extension/logout", undefined, { retry: false });
    } catch {
      /* local logout must always succeed */
    }
  }

  async listTokens(): Promise<{ id: string; device_label: string; created_at: string; revoked_at?: string }[]> {
    return this.request("GET", "/api/v1/extension/tokens");
  }

  async revokeToken(id: string): Promise<void> {
    await this.request("DELETE", `/api/v1/extension/tokens/${encodeURIComponent(id)}`);
  }
}
