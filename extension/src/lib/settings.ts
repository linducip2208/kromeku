import type { Settings } from "../types";
import { DEFAULT_SETTINGS } from "../types";
import { STORAGE_KEYS, type KeyValueStore } from "./storage";

export async function loadSettings(store: KeyValueStore): Promise<Settings> {
  const saved = await store.get<Partial<Settings>>(STORAGE_KEYS.settings);
  return { ...DEFAULT_SETTINGS, ...(saved ?? {}) };
}

export async function saveSettings(store: KeyValueStore, settings: Settings): Promise<void> {
  await store.set(STORAGE_KEYS.settings, settings);
}

export function isValidBaseUrl(raw: string): boolean {
  try {
    const url = new URL(/^https?:\/\//i.test(raw) ? raw : `http://${raw}`);
    return url.protocol === "http:" || url.protocol === "https:";
  } catch {
    return false;
  }
}
