import type { AuthState, ExtractedProduct, QueueStats, Settings } from "./types";
import { ApiClient, ApiError, AuthError, normalizeBaseUrl } from "./lib/api";
import { ProductQueue, readHistory, type QueueDraft, type QueueTransport } from "./lib/queue";
import { loadSettings, saveSettings } from "./lib/settings";
import { defaultStore, STORAGE_KEYS, type KeyValueStore } from "./lib/storage";
import { sha256Hex } from "./lib/hash";
import { dedupeKey } from "./lib/hash";
import type { Message } from "./messaging";

const store: KeyValueStore = defaultStore();
let queueInstance: ProductQueue | null = null;
let lastAuthError: string | null = null;

function makeClient(auth: AuthState): ApiClient {
  return new ApiClient(auth.baseUrl, auth.token);
}

async function getAuth(): Promise<AuthState | null> {
  const auth = await store.get<AuthState>(STORAGE_KEYS.auth);
  if (!auth) return null;
  if (auth.expiresAt && Date.parse(auth.expiresAt) < Date.now()) {
    await store.remove(STORAGE_KEYS.auth);
    return null;
  }
  return auth;
}

function makeQueue(): ProductQueue {
  if (queueInstance) return queueInstance;
  const transport: QueueTransport = {
    submit: async (product: ExtractedProduct, idempotencyKey: string) => {
      const auth = await getAuth();
      if (!auth) throw new AuthError("Not signed in. Open the extension to connect your workspace.");
      try {
        return await makeClient(auth).submitProduct(product, idempotencyKey);
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          await store.remove(STORAGE_KEYS.auth);
          lastAuthError = err.message;
        }
        throw err;
      }
    },
  };
  queueInstance = new ProductQueue(store, transport, { onProgress: (stats) => void updateBadge(stats) });
  return queueInstance;
}

async function updateBadge(stats: QueueStats): Promise<void> {
  if (typeof chrome === "undefined" || !chrome.action) return;
  const pending = stats.pending;
  if (pending > 0) {
    await chrome.action.setBadgeBackgroundColor({ color: stats.paused ? "#f59e0b" : "#4f46e5" });
    await chrome.action.setBadgeText({ text: String(Math.min(pending, 99)) });
  } else if (stats.failed > 0) {
    await chrome.action.setBadgeBackgroundColor({ color: "#dc2626" });
    await chrome.action.setBadgeText({ text: "!" });
  } else {
    await chrome.action.setBadgeText({ text: "" });
  }
}

async function broadcastQueue(): Promise<QueueStats> {
  const q = makeQueue();
  const stats = q.stats();
  await updateBadge(stats);
  return stats;
}

async function login(
  baseUrl: string,
  email: string,
  password: string,
  deviceLabel: string,
  browser: string,
  totpCode = "",
): Promise<AuthState> {
  const normalized = normalizeBaseUrl(baseUrl);
  const client = new ApiClient(normalized);
  const auth = await client.login(email, password, deviceLabel, browser, totpCode);
  await store.set(STORAGE_KEYS.auth, auth);
  const settings = await loadSettings(store);
  settings.baseUrl = normalized;
  if (deviceLabel) settings.deviceLabel = deviceLabel;
  await saveSettings(store, settings);
  lastAuthError = null;
  return auth;
}

async function refreshAuth(): Promise<AuthState | null> {
  const auth = await getAuth();
  if (!auth) return null;
  try {
    const client = makeClient(auth);
    const me = await client.me();
    const updated: AuthState = {
      ...auth,
      user: me.user,
      tenant: me.tenant,
      planId: me.entitlements?.plan_id ?? auth.planId,
      credits: me.credits_balance ?? auth.credits,
      sources: me.sources ?? auth.sources,
      connectors: me.connectors ?? auth.connectors,
    };
    await store.set(STORAGE_KEYS.auth, updated);
    return updated;
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      await store.remove(STORAGE_KEYS.auth);
      return null;
    }
    return auth;
  }
}

async function handle(msg: Message): Promise<unknown> {
  switch (msg.type) {
    case "LOGIN": {
      const auth = await login(msg.baseUrl, msg.email, msg.password, msg.deviceLabel, msg.browser, msg.totpCode ?? "");
      return { ok: true, auth };
    }
    case "LOGOUT": {
      const auth = await getAuth();
      if (auth) {
        await makeClient(auth).logout();
      }
      await store.remove(STORAGE_KEYS.auth);
      return { ok: true, auth: null };
    }
    case "GET_AUTH": {
      const auth = await getAuth();
      return { ok: true, auth };
    }
    case "REFRESH_AUTH": {
      const auth = await refreshAuth();
      return { ok: true, auth };
    }
    case "START_QUEUE": {
      const drafts: QueueDraft[] = msg.drafts.filter((d) => !!d.product);
      if (drafts.length === 0) return { ok: false, error: "No products to submit" };
      const q = makeQueue();
      await q.start(drafts, "direct");
      const stats = await q.process();
      return { ok: true, stats };
    }
    case "QUEUE_STATUS": {
      const q = makeQueue();
      await q.load();
      return { ok: true, stats: await broadcastQueue() };
    }
    case "PAUSE_QUEUE": {
      const stats = await makeQueue().pause();
      await updateBadge(stats);
      return { ok: true, stats };
    }
    case "RESUME_QUEUE": {
      const q = makeQueue();
      await q.resume();
      const stats = await q.resumeInterrupted();
      await updateBadge(stats);
      return { ok: true, stats };
    }
    case "CANCEL_QUEUE": {
      const stats = await makeQueue().cancel();
      await updateBadge(stats);
      return { ok: true, stats };
    }
    case "SUBMIT_PRODUCT": {
      const auth = await getAuth();
      if (!auth) throw new AuthError("Not signed in");
      const client = makeClient(auth);
      const idem = `ext:${await sha256Hex(dedupeKey(msg.product.url))}`;
      const result = await client.submitProduct(msg.product, idem);
      return { ok: true, ...result };
    }
    case "ENQUEUE_URLS": {
      const auth = await getAuth();
      if (!auth) throw new AuthError("Not signed in");
      const settings = await loadSettings(store);
      const client = makeClient(auth);
      const result = await client.enqueueUrls(msg.urls, msg.sourceId || settings.defaultSourceId || undefined);
      return { ok: true, ...result };
    }
    case "GET_HISTORY": {
      return { ok: true, history: await readHistory(store) };
    }
    case "GET_SETTINGS": {
      return { ok: true, settings: await loadSettings(store) };
    }
    case "SAVE_SETTINGS": {
      const settings: Settings = msg.settings;
      settings.baseUrl = normalizeBaseUrl(settings.baseUrl);
      await saveSettings(store, settings);
      return { ok: true, settings };
    }
    case "LIST_TOKENS": {
      const auth = await getAuth();
      if (!auth) throw new AuthError("Not signed in");
      const tokens = await makeClient(auth).listTokens();
      return { ok: true, tokens };
    }
    case "REVOKE_TOKEN": {
      const auth = await getAuth();
      if (!auth) throw new AuthError("Not signed in");
      await makeClient(auth).revokeToken(msg.id);
      return { ok: true };
    }
    case "OPEN_OPTIONS": {
      await chrome.runtime.openOptionsPage();
      return { ok: true };
    }
    default:
      return { ok: false, error: "Unknown message type" };
  }
}

if (typeof chrome !== "undefined" && chrome.runtime?.onMessage) {
  chrome.runtime.onMessage.addListener((message: unknown, _sender, sendResponse) => {
    const msg = message as Message;
    if (!msg || typeof msg.type !== "string") return false;
    handle(msg)
      .then((response) => sendResponse(response))
      .catch((err: unknown) => {
        const error = err instanceof Error ? err.message : "Unexpected error";
        const code = err instanceof ApiError ? err.code : undefined;
        sendResponse({ ok: false, error, ...(code ? { code } : {}) });
      });
    return true;
  });

  chrome.runtime.onInstalled.addListener(() => {
    void (async () => {
      const settings = await loadSettings(store);
      await saveSettings(store, settings);
      const q = makeQueue();
      await q.load();
      await broadcastQueue();
    })();
    chrome.alarms.create("resume-queue", { periodInMinutes: 1 });
  });

  chrome.runtime.onStartup.addListener(() => {
    void (async () => {
      const q = makeQueue();
      await q.load();
      await q.resumeInterrupted();
      await broadcastQueue();
    })();
  });

  chrome.alarms.onAlarm.addListener((alarm) => {
    if (alarm.name !== "resume-queue") return;
    void (async () => {
      const q = makeQueue();
      await q.load();
      await q.resumeInterrupted();
      await broadcastQueue();
    })();
  });

  // Warm the queue state so the badge reflects persisted work after a restart.
  void (async () => {
    const q = makeQueue();
    await q.load();
    await broadcastQueue();
  })();
}

export { handle, lastAuthError };
