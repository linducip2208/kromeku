import { describe, expect, it } from "vitest";
import { ApiError } from "../src/lib/api";
import { ProductQueue, readHistory, type QueueTransport } from "../src/lib/queue";
import { MemoryStore, STORAGE_KEYS } from "../src/lib/storage";
import type { ExtractedProduct, QueueState } from "../src/types";

const product: ExtractedProduct = {
  title: "Queue Product",
  url: "https://shop.example.com/product/queue-1",
  price: 10000,
  currency: "IDR",
  images: [],
  connector: "generic",
  extraction_method: "dom",
  extracted_at: new Date().toISOString(),
};

function noSleep(): Promise<void> {
  return Promise.resolve();
}

describe("ProductQueue", () => {
  it("retries a transient failure and records success", async () => {
    const store = new MemoryStore();
    let calls = 0;
    const transport: QueueTransport = {
      submit: async () => {
        calls++;
        if (calls === 1) throw new ApiError(503, "unavailable", "temporary", true);
        return { productId: "p1", created: true, qualityScore: 82 };
      },
    };
    const queue = new ProductQueue(store, transport, { sleep: noSleep, now: () => 1_000_000 });
    await queue.start([{ url: product.url, title: product.title, product }]);
    const stats = await queue.process();
    expect(calls).toBe(2);
    expect(stats.sent).toBe(1);
    expect(stats.failed).toBe(0);
    const state = await store.get<QueueState>(STORAGE_KEYS.queue);
    expect(state?.items[0]?.attempts).toBe(1);
    expect(state?.items[0]?.productId).toBe("p1");
    const history = await readHistory(store);
    expect(history[0]?.status).toBe("sent");
  });

  it("does not retry validation failures", async () => {
    const store = new MemoryStore();
    let calls = 0;
    const queue = new ProductQueue(
      store,
      {
        submit: async () => {
          calls++;
          throw new ApiError(422, "validation_error", "bad product", false);
        },
      },
      { sleep: noSleep, now: () => 2_000_000 },
    );
    await queue.start([{ url: product.url, title: product.title, product }]);
    const stats = await queue.process();
    expect(calls).toBe(1);
    expect(stats.failed).toBe(1);
    const history = await readHistory(store);
    expect(history[0]?.error).toContain("bad product");
  });

  it("skips a product submitted within the dedupe window", async () => {
    const store = new MemoryStore();
    let calls = 0;
    const queue = new ProductQueue(
      store,
      {
        submit: async () => {
          calls++;
          return { productId: "p1", created: true, qualityScore: 80 };
        },
      },
      { sleep: noSleep, now: () => 3_000_000 },
    );
    await queue.start([{ url: product.url, title: product.title, product }]);
    await queue.process();
    await queue.start([{ url: product.url, title: product.title, product }]);
    const stats = await queue.process();
    expect(calls).toBe(1);
    expect(stats.skipped).toBe(1);
  });

  it("honours pause and cancel", async () => {
    const store = new MemoryStore();
    let calls = 0;
    const transport: QueueTransport = {
      submit: async () => {
        calls++;
        return { productId: "p", created: true, qualityScore: 70 };
      },
    };
    const queue = new ProductQueue(store, transport, { sleep: noSleep, now: () => 4_000_000 });
    await queue.start([
      { url: product.url, title: "A", product },
      { url: "https://shop.example.com/product/queue-2", title: "B", product: { ...product, url: "https://shop.example.com/product/queue-2" } },
    ]);
    await queue.pause();
    const pausedStats = await queue.process();
    expect(calls).toBe(0);
    expect(pausedStats.pending).toBe(2);

    await queue.cancel();
    const canceled = queue.stats();
    expect(canceled.canceled).toBe(2);
    expect(canceled.pending).toBe(0);
  });

  it("recovers a stale sending item after a worker restart", async () => {
    const stale: QueueState = {
      id: "q_stale",
      createdAt: new Date(0).toISOString(),
      mode: "direct",
      paused: false,
      canceled: false,
      items: [
        {
          id: "i1",
          url: product.url,
          title: product.title,
          product,
          status: "sending",
          attempts: 1,
          updatedAt: new Date(Date.now() - 10 * 60 * 1000).toISOString(),
        },
      ],
    };
    const store = new MemoryStore({ [STORAGE_KEYS.queue]: stale });
    let calls = 0;
    const queue = new ProductQueue(
      store,
      {
        submit: async () => {
          calls++;
          return { productId: "p1", created: true, qualityScore: 75 };
        },
      },
      { sleep: noSleep, now: () => Date.now() },
    );
    await queue.load();
    expect(queue.current()?.items[0]?.status).toBe("pending");
    const stats = await queue.process();
    expect(calls).toBe(1);
    expect(stats.sent).toBe(1);
  });
});
