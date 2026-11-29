import { describe, expect, it, vi } from "vitest";
import { ApiClient, ApiError, AuthError, normalizeBaseUrl } from "../src/lib/api";
import type { ExtractedProduct } from "../src/types";

function payload(status: number, body: unknown) {
  return {
    ok: status >= 200 && status < 300,
    status,
    text: async () => JSON.stringify(body),
  } as unknown as Response;
}

const product: ExtractedProduct = {
  title: "Test",
  url: "https://shop.example.com/p/1",
  images: [],
  connector: "generic",
  extraction_method: "dom",
  extracted_at: new Date().toISOString(),
};

describe("normalizeBaseUrl", () => {
  it("adds a scheme and strips trailing slashes", () => {
    expect(normalizeBaseUrl("localhost:8080/")).toBe("http://localhost:8080");
    expect(normalizeBaseUrl("https://scraper.example.com/")).toBe("https://scraper.example.com");
  });
  it("rejects invalid URLs", () => {
    expect(() => normalizeBaseUrl("")).toThrow();
    expect(() => normalizeBaseUrl("ftp://example.com")).toThrow();
  });
});

describe("ApiClient", () => {
  it("logs in and stores the returned token", async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const fetchImpl = async (url: string, init?: RequestInit) => {
      calls.push({ url, init });
      return payload(201, {
        data: {
          token: "usext_test_token",
          expires_at: new Date(Date.now() + 86400000).toISOString(),
          user: { id: "u1", email: "a@b.c", name: "A", role: "owner" },
          tenant: { id: "t1", name: "T", slug: "t", plan: "pro" },
          entitlements: { plan_id: "pro" },
          credits_balance: 42,
          sources: [],
          connectors: [{ key: "generic", name: "Generic", version: "1.0.0" }],
        },
      });
    };
    const client = new ApiClient("http://localhost:8080/", "", { fetchImpl });
    const auth = await client.login("a@b.c", "Secret123!", "test device", "Chrome");
    expect(auth.token).toBe("usext_test_token");
    expect(auth.planId).toBe("pro");
    expect(auth.credits).toBe(42);
    expect(calls[0]?.url).toBe("http://localhost:8080/api/v1/extension/sessions");
    expect(JSON.parse(String(calls[0]?.init?.body))).toMatchObject({ device_label: "test device" });
  });

  it("sends bearer auth and idempotency keys on submission", async () => {
    let captured: RequestInit | undefined;
    const client = new ApiClient("http://localhost:8080", "usext_abc", {
      fetchImpl: async (_url, init) => {
        captured = init;
        return payload(201, { data: { product: { id: "p1" }, created: true, quality_score: 80 } });
      },
    });
    const result = await client.submitProduct(product, "ext:123");
    expect(result.productId).toBe("p1");
    expect(result.created).toBe(true);
    const headers = captured?.headers as Record<string, string>;
    expect(headers.Authorization).toBe("Bearer usext_abc");
    expect(headers["Idempotency-Key"]).toBe("ext:123");
  });

  it("retries transient failures with backoff", async () => {
    let attempts = 0;
    const sleep = vi.fn(async () => undefined);
    const client = new ApiClient("http://localhost:8080", "usext_abc", {
      sleep,
      fetchImpl: async () => {
        attempts++;
        if (attempts < 3) return payload(503, { error: { code: "unavailable", message: "try later" } });
        return payload(200, { data: { session: { id: "s1", total: 1 }, jobs: [{}] } });
      },
    });
    const data = await client.enqueueUrls(["https://shop.example.com/product/a"]);
    expect(attempts).toBe(3);
    expect(sleep).toHaveBeenCalledTimes(2);
    expect(data.accepted).toBe(1);
  });

  it("raises AuthError on 401 without retrying", async () => {
    let attempts = 0;
    const client = new ApiClient("http://localhost:8080", "usext_expired", {
      fetchImpl: async () => {
        attempts++;
        return payload(401, { error: { code: "unauthorized", message: "expired" } });
      },
    });
    await expect(client.submitProduct(product, "k")).rejects.toBeInstanceOf(AuthError);
    expect(attempts).toBe(1);
  });

  it("does not retry validation errors", async () => {
    let attempts = 0;
    const client = new ApiClient("http://localhost:8080", "usext_abc", {
      fetchImpl: async () => {
        attempts++;
        return payload(422, { error: { code: "validation_error", message: "invalid", details: { title: "required" } } });
      },
    });
    await expect(client.submitProduct(product, "k")).rejects.toMatchObject({ status: 422, retryable: false });
    expect(attempts).toBe(1);
    await expect(client.submitProduct(product, "k")).rejects.toBeInstanceOf(ApiError);
  });
});
