import type { Envelope, Meta, Session } from "./types";

const ACCESS_KEY = "usc.access";
const REFRESH_KEY = "usc.refresh";
export const AUTH_EVENT = "usc:unauthorized";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details?: unknown,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

function readToken(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function getAccessToken(): string | null {
  return readToken(ACCESS_KEY);
}

export function getRefreshToken(): string | null {
  return readToken(REFRESH_KEY);
}

export function setTokens(access: string, refresh?: string): void {
  window.localStorage.setItem(ACCESS_KEY, access);
  if (refresh) window.localStorage.setItem(REFRESH_KEY, refresh);
}

export function clearTokens(): void {
  window.localStorage.removeItem(ACCESS_KEY);
  window.localStorage.removeItem(REFRESH_KEY);
}

type Method = "GET" | "POST" | "PATCH" | "PUT" | "DELETE";

class ApiClient {
  private refreshPromise: Promise<boolean> | null = null;

  private async raw<T>(method: Method, path: string, body?: unknown, token?: string | null): Promise<Envelope<T>> {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const access = token === undefined ? getAccessToken() : token;
    if (access) headers.Authorization = `Bearer ${access}`;
    let response: Response;
    try {
      response = await fetch(`/api/v1${path}`, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
        credentials: "omit",
      });
    } catch {
      throw new ApiError(0, "network_error", "Cannot reach the API. Is the Go server running?");
    }
    const text = await response.text();
    let envelope: Envelope<T> | null = null;
    if (text) {
      try {
        envelope = JSON.parse(text) as Envelope<T>;
      } catch {
        envelope = null;
      }
    }
    if (!response.ok) {
      const err = envelope?.error;
      throw new ApiError(response.status, err?.code ?? `http_${response.status}`, err?.message ?? `Request failed (${response.status})`, err?.details);
    }
    if (!envelope) throw new ApiError(response.status, "invalid_response", "The server returned an invalid response");
    return envelope;
  }

  private async refresh(): Promise<boolean> {
    if (this.refreshPromise) return this.refreshPromise;
    const refreshToken = getRefreshToken();
    if (!refreshToken) return false;
    this.refreshPromise = (async () => {
      try {
        const envelope = await this.raw<Session>("POST", "/auth/refresh", { refresh_token: refreshToken }, null);
        setTokens(envelope.data.access_token, envelope.data.refresh_token);
        return true;
      } catch {
        clearTokens();
        window.dispatchEvent(new Event(AUTH_EVENT));
        return false;
      } finally {
        this.refreshPromise = null;
      }
    })();
    return this.refreshPromise;
  }

  async request<T>(method: Method, path: string, body?: unknown, retry = true): Promise<Envelope<T>> {
    try {
      return await this.raw<T>(method, path, body);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401 && retry && !path.startsWith("/auth/")) {
        if (await this.refresh()) {
          return this.raw<T>(method, path, body);
        }
      }
      throw err;
    }
  }

  get<T>(path: string): Promise<Envelope<T>> {
    return this.request<T>("GET", path);
  }

  post<T>(path: string, body?: unknown): Promise<Envelope<T>> {
    return this.request<T>("POST", path, body);
  }

  patch<T>(path: string, body?: unknown): Promise<Envelope<T>> {
    return this.request<T>("PATCH", path, body);
  }

  put<T>(path: string, body?: unknown): Promise<Envelope<T>> {
    return this.request<T>("PUT", path, body);
  }

  del<T>(path: string): Promise<Envelope<T>> {
    return this.request<T>("DELETE", path);
  }

  async login(email: string, password: string, totpCode?: string): Promise<Envelope<Session>> {
    const res = await this.raw<Session>(
      "POST",
      "/auth/login",
      { email, password, ...(totpCode ? { totp_code: totpCode } : {}) },
      null,
    );
    setTokens(res.data.access_token, res.data.refresh_token);
    return res;
  }

  async register(input: {
    organization_name: string;
    name: string;
    email: string;
    password: string;
    timezone?: string;
  }): Promise<Envelope<Session>> {
    const res = await this.raw<Session>("POST", "/auth/register", input, null);
    setTokens(res.data.access_token, res.data.refresh_token);
    return res;
  }

  async acceptInvite(input: { token: string; name: string; password: string }): Promise<Envelope<Session>> {
    const res = await this.raw<Session>("POST", "/auth/accept-invite", input, null);
    setTokens(res.data.access_token, res.data.refresh_token);
    return res;
  }

  async forgotPassword(email: string): Promise<Envelope<{ message: string; email_sent: boolean; reset_url?: string }>> {
    return this.raw("POST", "/auth/forgot-password", { email }, null);
  }

  async resetPassword(token: string, newPassword: string): Promise<Envelope<{ message: string }>> {
    return this.raw("POST", "/auth/reset-password", { token, new_password: newPassword }, null);
  }

  async verifyEmail(token: string): Promise<Envelope<{ email_verified: boolean; email: string }>> {
    return this.raw("POST", "/auth/verify-email", { token }, null);
  }

  async resendVerification(): Promise<Envelope<{ email_sent: boolean; verify_url?: string }>> {
    return this.request("POST", "/auth/verification/resend");
  }

  async logout(): Promise<void> {
    const refresh = getRefreshToken();
    try {
      await this.request("POST", "/auth/logout", { refresh_token: refresh ?? "" }, false);
    } catch {
      /* local logout always succeeds */
    }
    clearTokens();
  }

  async download(path: string, filename: string): Promise<void> {
    const token = getAccessToken();
    const res = await fetch(`/api/v1${path}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!res.ok) {
      throw new ApiError(res.status, "download_failed", "Could not download the file");
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = filename;
    anchor.click();
    URL.revokeObjectURL(url);
  }
}

export const api = new ApiClient();
export type { Meta };
