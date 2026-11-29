import type { AuthState, Settings } from "../types";
import { DEFAULT_SETTINGS } from "../types";
import type { Message } from "../messaging";

const $ = <T extends HTMLElement>(id: string): T => {
  const el = document.getElementById(id);
  if (!el) throw new Error(`Missing element #${id}`);
  return el as T;
};

let settings: Settings = { ...DEFAULT_SETTINGS };
let auth: AuthState | null = null;
let toastTimer: number | undefined;

async function send<T = unknown>(message: Message): Promise<T> {
  const response = (await chrome.runtime.sendMessage(message)) as T & { ok?: boolean; error?: string };
  if (!response) throw new Error("The extension background worker did not respond");
  if (response.ok === false) throw new Error(response.error ?? "Request failed");
  return response;
}

function toast(message: string, kind: "info" | "error" | "success" = "info"): void {
  const el = $("toast");
  el.textContent = message;
  el.className = `toast ${kind === "info" ? "" : kind}`;
  el.hidden = false;
  if (toastTimer) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    el.hidden = true;
  }, 4200);
}

function formatDate(iso: string | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

async function init(): Promise<void> {
  const settingsResponse = await send<{ settings: Settings }>({ type: "GET_SETTINGS" });
  settings = settingsResponse.settings;
  $<HTMLInputElement>("base-url").value = settings.baseUrl;
  $<HTMLInputElement>("device-label").value = settings.deviceLabel;
  $<HTMLInputElement>("auto-scroll").checked = settings.autoScroll;
  $<HTMLSelectElement>("submit-mode").value = settings.submitMode;
  $<HTMLTextAreaElement>("custom-rules").value =
    settings.customRules.length > 0 ? JSON.stringify(settings.customRules, null, 2) : "";

  const authResponse = await send<{ auth: AuthState | null }>({ type: "GET_AUTH" });
  auth = authResponse.auth;
  renderAuth();
  if (auth) await refreshAuth();
  await loadTokens();
}

function renderAuth(): void {
  const connection = $("connection");
  const logout = $<HTMLButtonElement>("logout-btn");
  if (!auth) {
    connection.hidden = true;
    logout.hidden = true;
    $("sources").textContent = "Sign in to load sources.";
    $("connectors").textContent = "Sign in to load connectors.";
    return;
  }
  connection.hidden = false;
  logout.hidden = false;
  $("ws-name").textContent = auth.tenant.name;
  $("ws-user").textContent = `${auth.user.name} <${auth.user.email}>`;
  $("ws-plan").textContent = (auth.planId ?? auth.tenant.plan ?? "").toUpperCase();
  $("ws-credits").textContent = String(auth.credits ?? 0);
  $("ws-expires").textContent = formatDate(auth.expiresAt);
  $<HTMLInputElement>("base-url").value = auth.baseUrl;

  const select = $<HTMLSelectElement>("default-source");
  select.innerHTML = "";
  const none = document.createElement("option");
  none.value = "";
  none.textContent = "No default source";
  select.appendChild(none);
  for (const source of auth.sources) {
    const option = document.createElement("option");
    option.value = source.id;
    option.textContent = `${source.name} (${source.connector})`;
    select.appendChild(option);
  }
  select.value = settings.defaultSourceId;

  const sources = $("sources");
  sources.innerHTML = "";
  if (auth.sources.length === 0) {
    sources.textContent = "No sources configured yet.";
  } else {
    for (const source of auth.sources) {
      const row = document.createElement("div");
      row.className = "list-row";
      const name = document.createElement("span");
      name.textContent = source.name;
      const meta = document.createElement("span");
      meta.className = "muted small";
      meta.textContent = `${source.connector} · ${source.status}`;
      row.append(name, meta);
      sources.appendChild(row);
    }
  }

  const connectors = $("connectors");
  connectors.innerHTML = "";
  if (auth.connectors.length === 0) {
    connectors.textContent = "No connectors reported by the server.";
  } else {
    for (const connector of auth.connectors) {
      const row = document.createElement("div");
      row.className = "list-row";
      const name = document.createElement("span");
      name.textContent = connector.name;
      const meta = document.createElement("span");
      meta.className = "muted small";
      meta.textContent = `v${connector.version}`;
      row.append(name, meta);
      connectors.appendChild(row);
    }
  }
}

async function refreshAuth(): Promise<void> {
  try {
    const response = await send<{ auth: AuthState | null }>({ type: "REFRESH_AUTH" });
    auth = response.auth;
    renderAuth();
    if (auth) await loadTokens();
  } catch (err) {
    toast(err instanceof Error ? err.message : "Could not refresh status", "error");
  }
}

async function loadTokens(): Promise<void> {
  const container = $("tokens");
  container.innerHTML = "";
  if (!auth) {
    container.textContent = "Sign in to list sessions.";
    return;
  }
  try {
    const response = await send<{
      tokens: { id: string; device_label: string; created_at: string; last_seen_at?: string; revoked_at?: string }[];
    }>({ type: "LIST_TOKENS" });
    if (response.tokens.length === 0) {
      container.textContent = "No extension sessions found.";
      return;
    }
    for (const token of response.tokens) {
      const row = document.createElement("div");
      row.className = "list-row";
      const info = document.createElement("div");
      const name = document.createElement("div");
      name.textContent = token.device_label || "Chrome extension";
      const meta = document.createElement("div");
      meta.className = "muted small";
      meta.textContent = token.revoked_at
        ? `Revoked ${formatDate(token.revoked_at)}`
        : `Created ${formatDate(token.created_at)}${token.last_seen_at ? ` · last used ${formatDate(token.last_seen_at)}` : ""}`;
      info.append(name, meta);
      const action = document.createElement("button");
      action.className = "btn ghost";
      action.textContent = token.revoked_at ? "Revoked" : "Revoke";
      action.disabled = !!token.revoked_at;
      action.addEventListener("click", () => {
        void (async () => {
          try {
            await send({ type: "REVOKE_TOKEN", id: token.id });
            toast("Session revoked", "success");
            await loadTokens();
          } catch (err) {
            toast(err instanceof Error ? err.message : "Revoke failed", "error");
          }
        })();
      });
      row.append(info, action);
      container.appendChild(row);
    }
  } catch (err) {
    container.textContent = err instanceof Error ? err.message : "Could not load sessions";
  }
}

function parseCustomRules(raw: string): Settings["customRules"] {
  const trimmed = raw.trim();
  if (!trimmed) return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch (err) {
    throw new Error(`Invalid JSON: ${err instanceof Error ? err.message : "parse error"}`);
  }
  if (!Array.isArray(parsed)) throw new Error("Rules must be a JSON array");
  return parsed.map((rule, index) => {
    if (!rule || typeof rule !== "object") throw new Error(`Rule ${index + 1} is not an object`);
    const r = rule as Record<string, unknown>;
    if (!Array.isArray(r.hosts) || r.hosts.length === 0 || !r.hosts.every((h) => typeof h === "string")) {
      throw new Error(`Rule ${index + 1} needs a non-empty hosts array`);
    }
    if (!r.selectors || typeof r.selectors !== "object") {
      throw new Error(`Rule ${index + 1} needs a selectors object`);
    }
    const selectors = r.selectors as Record<string, unknown>;
    const known = [
      "title", "price", "originalPrice", "description", "images", "brand", "category",
      "seller", "sku", "stock", "rating", "reviewCount", "soldCount", "productLink",
    ];
    for (const [key, value] of Object.entries(selectors)) {
      if (!known.includes(key)) throw new Error(`Rule ${index + 1}: unknown selector field "${key}"`);
      if (!Array.isArray(value) || !value.every((v) => typeof v === "string")) {
        throw new Error(`Rule ${index + 1}: selector "${key}" must be an array of strings`);
      }
    }
    return {
      hosts: (r.hosts as string[]).map((h) => h.trim()).filter(Boolean),
      selectors: r.selectors as Settings["customRules"][number]["selectors"],
      ...(typeof r.currency === "string" ? { currency: r.currency } : {}),
    };
  });
}

async function saveAll(includeRules: boolean): Promise<void> {
  const baseUrl = $<HTMLInputElement>("base-url").value.trim();
  const next: Settings = {
    ...settings,
    baseUrl,
    deviceLabel: $<HTMLInputElement>("device-label").value.trim() || "Chrome extension",
    autoScroll: $<HTMLInputElement>("auto-scroll").checked,
    submitMode: $<HTMLSelectElement>("submit-mode").value === "queue" ? "queue" : "direct",
    defaultSourceId: $<HTMLSelectElement>("default-source").value,
  };
  if (includeRules) {
    try {
      next.customRules = parseCustomRules($<HTMLTextAreaElement>("custom-rules").value);
      $("rules-error").hidden = true;
    } catch (err) {
      const el = $("rules-error");
      el.textContent = err instanceof Error ? err.message : "Invalid rules";
      el.hidden = false;
      return;
    }
  }
  settings = (await send<{ settings: Settings }>({ type: "SAVE_SETTINGS", settings: next })).settings;
  toast("Settings saved", "success");
}

$("login-form").addEventListener("submit", (event) => {
  event.preventDefault();
  void (async () => {
    const error = $("login-error");
    error.hidden = true;
    const button = $<HTMLButtonElement>("login-btn");
    button.disabled = true;
    try {
      const response = await send<{ auth: AuthState }>({
        type: "LOGIN",
        baseUrl: $<HTMLInputElement>("base-url").value.trim(),
        email: $<HTMLInputElement>("email").value.trim(),
        password: $<HTMLInputElement>("password").value,
        deviceLabel: $<HTMLInputElement>("device-label").value.trim() || "Chrome extension",
        browser: navigator.userAgent.includes("Edg/") ? "Edge" : "Chrome",
        totpCode: $<HTMLInputElement>("login-totp").value.trim() || undefined,
      });
      auth = response.auth;
      $<HTMLInputElement>("password").value = "";
      $<HTMLInputElement>("login-totp").value = "";
      renderAuth();
      await loadTokens();
      toast("Workspace connected", "success");
    } catch (err) {
      error.textContent = err instanceof Error ? err.message : "Sign-in failed";
      error.hidden = false;
    } finally {
      button.disabled = false;
    }
  })();
});

$("logout-btn").addEventListener("click", () => {
  void (async () => {
    await send({ type: "LOGOUT" });
    auth = null;
    renderAuth();
    $("tokens").textContent = "Sign in to list sessions.";
    toast("Signed out of this browser", "success");
  })();
});

$("refresh-btn").addEventListener("click", () => void refreshAuth());
$("save-settings").addEventListener("click", () => void saveAll(false));
$("save-rules").addEventListener("click", () => void saveAll(true));
$("format-rules").addEventListener("click", () => {
  try {
    const rules = parseCustomRules($<HTMLTextAreaElement>("custom-rules").value);
    $<HTMLTextAreaElement>("custom-rules").value = JSON.stringify(rules, null, 2);
    $("rules-error").hidden = true;
    toast("Rules are valid", "success");
  } catch (err) {
    const el = $("rules-error");
    el.textContent = err instanceof Error ? err.message : "Invalid rules";
    el.hidden = false;
  }
});
$("refresh-tokens").addEventListener("click", () => void loadTokens());

$("clear-queue").addEventListener("click", () => {
  void chrome.storage.local.remove(["queue"]).then(() => {
    $("data-status").textContent = "Pending queue cleared.";
  });
});
$("clear-history").addEventListener("click", () => {
  void chrome.storage.local.remove(["history", "submitted"]).then(() => {
    $("data-status").textContent = "Local submission history cleared.";
  });
});
$("clear-all").addEventListener("click", () => {
  if (!window.confirm("Remove the extension token, queue and local history from this browser?")) return;
  void chrome.storage.local.clear().then(() => {
    auth = null;
    renderAuth();
    $("data-status").textContent = "All local extension data removed.";
  });
});

$("version").textContent = `v${chrome.runtime.getManifest().version}`;

void init().catch((err) => {
  toast(err instanceof Error ? err.message : "Settings failed to load", "error");
});

export { parseCustomRules };
