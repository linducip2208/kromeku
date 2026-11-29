/** Cross-context storage with an in-memory implementation for tests. */
export interface KeyValueStore {
  get<T>(key: string): Promise<T | undefined>;
  set<T>(key: string, value: T): Promise<void>;
  remove(key: string): Promise<void>;
}

function hasChromeStorage(): boolean {
  return typeof chrome !== "undefined" && !!chrome.storage?.local;
}

export class ChromeStore implements KeyValueStore {
  async get<T>(key: string): Promise<T | undefined> {
    if (!hasChromeStorage()) return undefined;
    const result = await chrome.storage.local.get(key);
    return result[key] as T | undefined;
  }

  async set<T>(key: string, value: T): Promise<void> {
    if (!hasChromeStorage()) return;
    await chrome.storage.local.set({ [key]: value });
  }

  async remove(key: string): Promise<void> {
    if (!hasChromeStorage()) return;
    await chrome.storage.local.remove(key);
  }
}

export class MemoryStore implements KeyValueStore {
  private readonly data = new Map<string, unknown>();

  constructor(seed: Record<string, unknown> = {}) {
    Object.entries(seed).forEach(([k, v]) => this.data.set(k, structuredClone(v)));
  }

  async get<T>(key: string): Promise<T | undefined> {
    const value = this.data.get(key);
    return value === undefined ? undefined : (structuredClone(value) as T);
  }

  async set<T>(key: string, value: T): Promise<void> {
    this.data.set(key, structuredClone(value));
  }

  async remove(key: string): Promise<void> {
    this.data.delete(key);
  }

  snapshot(): Record<string, unknown> {
    return Object.fromEntries(this.data);
  }
}

export const STORAGE_KEYS = {
  auth: "auth",
  settings: "settings",
  queue: "queue",
  submitted: "submitted",
  history: "history",
} as const;

export function defaultStore(): KeyValueStore {
  return hasChromeStorage() ? new ChromeStore() : new MemoryStore();
}
