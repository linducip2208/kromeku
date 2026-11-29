import type {
  ExtractedProduct,
  HistoryEntry,
  QueueItem,
  QueueState,
  QueueStats,
  SubmitResult,
} from "../types";
import { ApiError } from "./api";
import { dedupeKey, sha256Hex } from "./hash";
import { STORAGE_KEYS, type KeyValueStore } from "./storage";

export interface QueueDraft {
  url: string;
  title: string;
  product?: ExtractedProduct;
}

export interface QueueTransport {
  submit(product: ExtractedProduct, idempotencyKey: string): Promise<SubmitResult>;
}

export interface QueueOptions {
  now?: () => number;
  sleep?: (ms: number) => Promise<void>;
  maxAttempts?: number;
  dedupeWindowMs?: number;
  onProgress?: (stats: QueueStats) => void;
}

const HISTORY_LIMIT = 50;
const SUBMITTED_LIMIT = 1000;

export async function readHistory(store: KeyValueStore): Promise<HistoryEntry[]> {
  return (await store.get<HistoryEntry[]>(STORAGE_KEYS.history)) ?? [];
}

export async function appendHistory(store: KeyValueStore, entry: HistoryEntry): Promise<void> {
  const list = await readHistory(store);
  list.unshift(entry);
  await store.set(STORAGE_KEYS.history, list.slice(0, HISTORY_LIMIT));
}

export class ProductQueue {
  private state: QueueState | null = null;
  private running = false;
  private readonly now: () => number;
  private readonly sleep: (ms: number) => Promise<void>;
  private readonly maxAttempts: number;
  private readonly dedupeWindowMs: number;

  constructor(
    private readonly store: KeyValueStore,
    private readonly transport: QueueTransport,
    private readonly options: QueueOptions = {},
  ) {
    this.now = options.now ?? (() => Date.now());
    this.sleep = options.sleep ?? ((ms) => new Promise((resolve) => setTimeout(resolve, ms)));
    this.maxAttempts = options.maxAttempts ?? 3;
    this.dedupeWindowMs = options.dedupeWindowMs ?? 24 * 60 * 60 * 1000;
  }

  async load(): Promise<QueueState | null> {
    const state = (await this.store.get<QueueState>(STORAGE_KEYS.queue)) ?? null;
    if (!state) {
      this.state = null;
      return null;
    }
    // A "sending" item older than two minutes means the service worker died
    // mid-flight; retry it on the next run.
    let changed = false;
    const now = this.now();
    for (const item of state.items) {
      if (item.status === "sending" && now - Date.parse(item.updatedAt) > 120_000) {
        item.status = "pending";
        item.updatedAt = new Date(now).toISOString();
        changed = true;
      }
    }
    this.state = state;
    if (changed) await this.persist();
    return state;
  }

  current(): QueueState | null {
    return this.state;
  }

  stats(): QueueStats {
    const state = this.state;
    if (!state) {
      return { total: 0, pending: 0, sent: 0, failed: 0, skipped: 0, canceled: 0, running: false, paused: false, done: true };
    }
    const count = (status: QueueItem["status"]) => state.items.filter((i) => i.status === status).length;
    const pending = count("pending") + count("sending");
    return {
      total: state.items.length,
      pending,
      sent: count("sent"),
      failed: count("failed"),
      skipped: count("skipped"),
      canceled: count("canceled"),
      running: this.running,
      paused: state.paused,
      done: state.items.length > 0 && pending === 0 && !this.running,
    };
  }

  async start(drafts: QueueDraft[], mode: "direct" | "queue" = "direct"): Promise<QueueStats> {
    if (this.running) throw new Error("An extraction is already running");
    const createdAt = new Date(this.now()).toISOString();
    const items: QueueItem[] = drafts.map((draft, index) => ({
      id: `${this.now()}-${index}-${Math.random().toString(36).slice(2, 8)}`,
      url: draft.url,
      title: draft.title,
      ...(draft.product ? { product: draft.product } : {}),
      status: "pending",
      attempts: 0,
      updatedAt: createdAt,
    }));
    this.state = { id: `q_${this.now()}`, createdAt, mode, paused: false, canceled: false, items };
    await this.persist();
    this.notify();
    return this.stats();
  }

  async process(): Promise<QueueStats> {
    if (this.running) return this.stats();
    if (!this.state) await this.load();
    const state = this.state;
    if (!state || state.mode !== "direct") return this.stats();
    this.running = true;
    this.notify();
    try {
      for (const item of state.items) {
        if (item.status !== "pending") continue;
        if (state.canceled) {
          item.status = "canceled";
          item.updatedAt = new Date(this.now()).toISOString();
          await this.persist();
          continue;
        }
        if (state.paused) break;

        if (await this.isDuplicate(item.url)) {
          item.status = "skipped";
          item.error = "Already submitted recently";
          item.updatedAt = new Date(this.now()).toISOString();
          await this.appendHistory(item, "skipped");
          await this.persist();
          continue;
        }
        if (!item.product) {
          item.status = "failed";
          item.error = "No extracted product payload";
          item.updatedAt = new Date(this.now()).toISOString();
          await this.appendHistory(item, "failed");
          await this.persist();
          continue;
        }

        item.status = "sending";
        item.updatedAt = new Date(this.now()).toISOString();
        await this.persist();
        this.notify();

        let attempt = 0;
        while (attempt < this.maxAttempts) {
          try {
            const idem = `ext:${await sha256Hex(dedupeKey(item.url))}`;
            const result = await this.transport.submit(item.product, idem);
            item.status = "sent";
            item.productId = result.productId;
            item.error = undefined;
            item.updatedAt = new Date(this.now()).toISOString();
            await this.markSubmitted(item.url);
            await this.appendHistory(item, "sent");
            break;
          } catch (err) {
            attempt++;
            item.attempts = attempt;
            item.error = err instanceof Error ? err.message : "Submission failed";
            item.updatedAt = new Date(this.now()).toISOString();
            const retryable = !(err instanceof ApiError) || err.retryable;
            if (attempt < this.maxAttempts && retryable) {
              await this.persist();
              this.notify();
              await this.sleep(Math.min(8000, 500 * 2 ** (attempt - 1)));
              continue;
            }
            item.status = "failed";
            await this.appendHistory(item, "failed");
            break;
          }
        }
        await this.persist();
        this.notify();
      }
    } finally {
      this.running = false;
      await this.persist();
      this.notify();
    }
    return this.stats();
  }

  async pause(): Promise<QueueStats> {
    if (this.state) {
      this.state.paused = true;
      await this.persist();
    }
    this.notify();
    return this.stats();
  }

  async resume(): Promise<QueueStats> {
    if (this.state) {
      this.state.paused = false;
      this.state.canceled = false;
      await this.persist();
    }
    this.notify();
    return this.stats();
  }

  async cancel(): Promise<QueueStats> {
    if (this.state) {
      this.state.canceled = true;
      for (const item of this.state.items) {
        if (item.status === "pending") {
          item.status = "canceled";
          item.updatedAt = new Date(this.now()).toISOString();
        }
      }
      await this.persist();
    }
    this.notify();
    return this.stats();
  }

  /** Resumes pending work after a browser/service-worker restart. */
  async resumeInterrupted(): Promise<QueueStats> {
    const state = await this.load();
    if (!state || state.paused || state.canceled) return this.stats();
    if (!state.items.some((i) => i.status === "pending")) return this.stats();
    return this.process();
  }

  private async isDuplicate(url: string): Promise<boolean> {
    const submitted = (await this.store.get<Record<string, number>>(STORAGE_KEYS.submitted)) ?? {};
    const at = submitted[await sha256Hex(dedupeKey(url))];
    return typeof at === "number" && this.now() - at < this.dedupeWindowMs;
  }

  private async markSubmitted(url: string): Promise<void> {
    const submitted = (await this.store.get<Record<string, number>>(STORAGE_KEYS.submitted)) ?? {};
    submitted[await sha256Hex(dedupeKey(url))] = this.now();
    const entries = Object.entries(submitted)
      .sort((a, b) => b[1] - a[1])
      .slice(0, SUBMITTED_LIMIT);
    await this.store.set(STORAGE_KEYS.submitted, Object.fromEntries(entries));
  }

  private async appendHistory(item: QueueItem, status: HistoryEntry["status"]): Promise<void> {
    await appendHistory(this.store, {
      id: item.id,
      at: new Date(this.now()).toISOString(),
      title: item.title,
      url: item.url,
      status,
      ...(item.productId ? { productId: item.productId } : {}),
      ...(item.error ? { error: item.error } : {}),
    });
  }

  private async persist(): Promise<void> {
    if (this.state) await this.store.set(STORAGE_KEYS.queue, this.state);
  }

  private notify(): void {
    this.options.onProgress?.(this.stats());
  }
}
