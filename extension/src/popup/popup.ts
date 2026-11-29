import type {
  AuthState,
  Detection,
  ExtractedProduct,
  HistoryEntry,
  ListingItem,
  QueueStats,
  Settings,
} from "../types";
import { detectionLabel } from "../extractor/detect";
import { formatMoney, roundPrice } from "../lib/money";
import { missingFields, qualityScore } from "../extractor/product";
import type { Message } from "../messaging";

const $ = <T extends HTMLElement>(id: string): T => {
  const el = document.getElementById(id);
  if (!el) throw new Error(`Missing element #${id}`);
  return el as T;
};

let auth: AuthState | null = null;
let settings: Settings | null = null;
let detection: Detection | null = null;
let product: ExtractedProduct | null = null;
let listing: ListingItem[] = [];
const selected = new Set<string>();
let pollTimer: number | undefined;
let activeTabId: number | undefined;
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

function setBusy(button: HTMLButtonElement, busy: boolean, label?: string): void {
  button.disabled = busy;
  if (label) button.textContent = busy ? "Working…" : label;
}

async function init(): Promise<void> {
  settings = (await send<{ settings: Settings }>({ type: "GET_SETTINGS" })).settings;
  $<HTMLInputElement>("login-base-url").value = settings.baseUrl;
  $<HTMLInputElement>("login-device").value = settings.deviceLabel;
  $<HTMLInputElement>("auto-scroll").checked = settings.autoScroll;

  const authResponse = await send<{ auth: AuthState | null }>({ type: "GET_AUTH" });
  auth = authResponse.auth;
  if (!auth) {
    showLogin();
    return;
  }
  await showMain();
}

function showLogin(): void {
  $("login-view").hidden = false;
  $("main-view").hidden = true;
  updateStatusbar();
  if (pollTimer) window.clearInterval(pollTimer);
}

async function showMain(): Promise<void> {
  $("login-view").hidden = true;
  $("main-view").hidden = false;
  updateWorkspace();
  updateStatusbar();
  try {
    const refreshed = await send<{ auth: AuthState | null }>({ type: "REFRESH_AUTH" });
    if (refreshed.auth) {
      auth = refreshed.auth;
      updateWorkspace();
      updateStatusbar();
    } else {
      showLogin();
      return;
    }
  } catch {
    /* keep cached auth if the server is temporarily unreachable */
  }
  await detectActivePage();
  await refreshActivity();
  if (pollTimer) window.clearInterval(pollTimer);
  pollTimer = window.setInterval(() => void refreshActivity(), 1500);
}

function updateWorkspace(): void {
  if (!auth) return;
  $("workspace-label").textContent = auth.tenant.name;
  $("plan-text").textContent = `${(auth.planId ?? auth.tenant.plan ?? "").toUpperCase()} · ${auth.credits ?? 0} credits`;
}

function updateStatusbar(): void {
  const dot = $("conn-dot");
  const text = $("conn-text");
  if (auth) {
    dot.classList.add("connected");
    text.textContent = auth.user.email;
  } else {
    dot.classList.remove("connected");
    text.textContent = "Disconnected";
  }
}

// ------------------------------------------------------------------- tabs ---

function selectTab(name: "product" | "listing" | "activity"): void {
  document.querySelectorAll<HTMLButtonElement>(".tab").forEach((tab) => {
    tab.classList.toggle("active", tab.dataset.tab === name);
  });
  for (const panel of ["product", "listing", "activity"] as const) {
    $(`tab-${panel}`).hidden = panel !== name;
  }
}

// --------------------------------------------------------------- detection ---

async function activeTab(): Promise<chrome.tabs.Tab | undefined> {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  return tab;
}

async function contentRequest<T>(tabId: number, message: Message): Promise<T> {
  try {
    return (await chrome.tabs.sendMessage(tabId, message)) as T;
  } catch {
    // The content script may not be present yet (e.g. just installed).
    await chrome.scripting.executeScript({ target: { tabId }, files: ["content.js"] });
    return (await chrome.tabs.sendMessage(tabId, message)) as T;
  }
}

async function detectActivePage(): Promise<void> {
  const banner = $("page-kind");
  banner.textContent = "Detecting…";
  banner.className = "pill";
  const tab = await activeTab();
  activeTabId = tab?.id;
  const url = tab?.url ?? "";
  if (!tab?.id || /^(chrome|edge|about|devtools|chrome-extension):/i.test(url) || url.includes("chrome.google.com/webstore")) {
    banner.textContent = "Restricted page";
    banner.className = "pill warn";
    $("page-adapter").textContent = "";
    $("page-meta").textContent = "Chrome does not allow extensions to read browser or store pages.";
    $("product-empty").hidden = false;
    $("product-panel").hidden = true;
    return;
  }
  try {
    const response = await contentRequest<{ ok: boolean; detection: Detection; url: string; title: string; error?: string }>(
      tab.id,
      { type: "DETECT" },
    );
    if (!response.ok) throw new Error(response.error ?? "Detection failed");
    detection = response.detection;
    const label = detectionLabel(detection.kind);
    banner.textContent = label;
    banner.className = detection.kind === "unsupported" ? "pill warn" : "pill";
    $("page-adapter").textContent = `${detection.adapterName} · ${Math.round(detection.confidence * 100)}%`;
    const bits: string[] = [];
    if (detection.productLinks > 0) bits.push(`${detection.productLinks} product links`);
    if (detection.pagination) bits.push("paginated");
    if (detection.infiniteScroll) bits.push("infinite scroll");
    if (detection.lazyImages > 0) bits.push(`${detection.lazyImages} lazy images`);
    $("page-meta").textContent = bits.join(" · ");

    if (detection.kind === "product") {
      selectTab("product");
      await extractCurrentProduct(false);
    } else if (["listing", "search", "store", "category"].includes(detection.kind)) {
      selectTab("listing");
      await scanListing(false);
    } else {
      selectTab("product");
      $("product-empty").hidden = false;
      $("product-panel").hidden = true;
    }
  } catch (err) {
    banner.textContent = "Cannot read page";
    banner.className = "pill warn";
    $("page-meta").textContent = err instanceof Error ? err.message : "Content script unavailable";
  }
}

// ---------------------------------------------------------------- product ---

function fillProductForm(p: ExtractedProduct): void {
  $<HTMLInputElement>("f-title").value = p.title;
  $<HTMLInputElement>("f-price").value = p.price !== undefined ? String(p.price) : "";
  $<HTMLInputElement>("f-currency").value = p.currency ?? "";
  $<HTMLInputElement>("f-original").value = p.original_price !== undefined ? String(p.original_price) : "";
  $<HTMLInputElement>("f-stock").value = p.stock !== undefined ? String(p.stock) : "";
  $<HTMLInputElement>("f-brand").value = p.brand ?? "";
  $<HTMLInputElement>("f-category").value = p.category ?? "";
  $<HTMLInputElement>("f-seller").value = p.seller_name ?? "";
  $<HTMLInputElement>("f-sku").value = p.sku ?? "";
  $<HTMLTextAreaElement>("f-description").value = p.description ?? "";
  $("product-url").textContent = p.url;

  const thumbs = $("product-images");
  thumbs.innerHTML = "";
  p.images.slice(0, 6).forEach((img) => {
    const el = document.createElement("img");
    el.src = img.url;
    el.alt = img.alt ?? p.title;
    el.loading = "lazy";
    el.referrerPolicy = "no-referrer";
    thumbs.appendChild(el);
  });
  if (p.images.length === 0) {
    const placeholder = document.createElement("div");
    placeholder.className = "muted tiny";
    placeholder.textContent = "No images extracted";
    thumbs.appendChild(placeholder);
  }

  const score = qualityScore(p);
  const badge = $("quality-badge");
  badge.textContent = String(score);
  badge.className = `score ${score >= 75 ? "" : score >= 50 ? "medium" : "low"}`;
  $("quality-missing").textContent = missingFields(p).length
    ? `Missing: ${missingFields(p).slice(0, 6).join(", ")}`
    : "All key fields present";

  const warnings = $("product-warnings");
  if (p.warnings && p.warnings.length > 0) {
    warnings.textContent = p.warnings.slice(0, 4).join(" · ");
    warnings.hidden = false;
  } else {
    warnings.hidden = true;
  }
}

async function extractCurrentProduct(showToast = true): Promise<void> {
  if (!activeTabId) return;
  const empty = $("product-empty");
  const panel = $("product-panel");
  try {
    const response = await contentRequest<{ ok: boolean; product: ExtractedProduct; qualityScore: number; error?: string }>(
      activeTabId,
      { type: "EXTRACT_PRODUCT" },
    );
    if (!response.ok) throw new Error(response.error ?? "Could not extract this page");
    product = response.product;
    empty.hidden = true;
    panel.hidden = false;
    fillProductForm(product);
    if (showToast) toast(`Extracted ${product.title.slice(0, 40)}…`, "success");
  } catch (err) {
    product = null;
    empty.hidden = false;
    panel.hidden = true;
    if (showToast) toast(err instanceof Error ? err.message : "Extraction failed", "error");
  }
}

function readProductEdits(): ExtractedProduct | null {
  if (!product) return null;
  const priceRaw = $<HTMLInputElement>("f-price").value.trim();
  const originalRaw = $<HTMLInputElement>("f-original").value.trim();
  const stockRaw = $<HTMLInputElement>("f-stock").value.trim();
  const currency = $<HTMLInputElement>("f-currency").value.trim().toUpperCase();
  const edited: ExtractedProduct = {
    ...product,
    title: $<HTMLInputElement>("f-title").value.trim(),
    currency: currency || "IDR",
    description: $<HTMLTextAreaElement>("f-description").value.trim() || undefined,
    brand: $<HTMLInputElement>("f-brand").value.trim() || undefined,
    category: $<HTMLInputElement>("f-category").value.trim() || undefined,
    seller_name: $<HTMLInputElement>("f-seller").value.trim() || undefined,
    sku: $<HTMLInputElement>("f-sku").value.trim() || undefined,
  };
  if (priceRaw) {
    const parsed = Number.parseFloat(priceRaw);
    if (!Number.isFinite(parsed) || parsed < 0) {
      toast("Price must be a positive number", "error");
      return null;
    }
    edited.price = roundPrice(parsed, edited.currency ?? "IDR");
  } else {
    delete edited.price;
  }
  if (originalRaw) {
    const parsed = Number.parseFloat(originalRaw);
    if (Number.isFinite(parsed) && parsed > 0) edited.original_price = roundPrice(parsed, edited.currency ?? "IDR");
  } else {
    delete edited.original_price;
  }
  if (stockRaw) {
    const parsed = Number.parseInt(stockRaw, 10);
    if (Number.isFinite(parsed) && parsed >= 0) edited.stock = parsed;
  } else {
    delete edited.stock;
  }
  if (!edited.title || edited.title.length < 2) {
    toast("A product title is required", "error");
    return null;
  }
  return edited;
}

async function submitProduct(): Promise<void> {
  const edited = readProductEdits();
  if (!edited) return;
  const button = $<HTMLButtonElement>("submit-product");
  setBusy(button, true, "Send to workspace");
  try {
    const response = await send<{ stats: QueueStats }>({
      type: "START_QUEUE",
      drafts: [{ url: edited.url, title: edited.title, product: edited }],
    });
    const sent = response.stats.sent;
    const skipped = response.stats.skipped;
    if (sent > 0) toast("Product saved to your workspace", "success");
    else if (skipped > 0) toast("Already submitted recently — skipped duplicate", "info");
    else toast("Submission did not complete. Check Activity for details.", "error");
    await showMain();
    selectTab("activity");
    await refreshActivity();
  } catch (err) {
    toast(err instanceof Error ? err.message : "Submission failed", "error");
  } finally {
    setBusy(button, false, "Send to workspace");
  }
}

// ---------------------------------------------------------------- listing ---

function renderListing(): void {
  const list = $("listing-list");
  list.innerHTML = "";
  const withPrice = listing.filter((i) => i.price !== undefined).length;
  $("listing-summary").textContent = listing.length
    ? `${listing.length} products · ${withPrice} with price`
    : "No products found. Scroll the page or scan again.";
  $("listing-actions").hidden = listing.length === 0;
  listing.forEach((item) => {
    const row = document.createElement("label");
    row.className = "listing-row";

    const check = document.createElement("input");
    check.type = "checkbox";
    check.checked = selected.has(item.url);
    check.addEventListener("change", () => {
      if (check.checked) selected.add(item.url);
      else selected.delete(item.url);
      updateSendButtons();
    });

    const img = document.createElement("img");
    img.alt = "";
    img.loading = "lazy";
    img.referrerPolicy = "no-referrer";
    if (item.image) img.src = item.image;

    const meta = document.createElement("div");
    meta.className = "meta";
    const title = document.createElement("strong");
    title.textContent = item.title;
    const price = document.createElement("span");
    price.className = "price";
    price.textContent = item.price !== undefined ? `${item.currency ?? ""} ${formatMoney(item.price, item.currency ?? "")}` : "No price";
    meta.append(title, price);

    row.append(check, img, meta);
    list.appendChild(row);
  });
  updateSendButtons();
}

function updateSendButtons(): void {
  const count = selected.size;
  $<HTMLButtonElement>("send-basic").textContent = `Send basic data (${count})`;
  $<HTMLButtonElement>("queue-urls").textContent = `Queue for backend (${count})`;
}

async function scanListing(autoScroll = false): Promise<void> {
  if (!activeTabId) return;
  const button = $<HTMLButtonElement>("scan-btn");
  setBusy(button, true, "Scan");
  try {
    const response = await contentRequest<{ ok: boolean; items: ListingItem[]; error?: string }>(activeTabId, {
      type: "COLLECT_LISTING",
      autoScroll,
    });
    if (!response.ok) throw new Error(response.error ?? "Scan failed");
    listing = response.items;
    selected.clear();
    listing.slice(0, 100).forEach((i) => selected.add(i.url));
    renderListing();
    if (listing.length === 0) toast("No product cards detected on this page", "info");
  } catch (err) {
    toast(err instanceof Error ? err.message : "Scan failed", "error");
  } finally {
    setBusy(button, false, "Scan");
  }
}

function selectedItems(): ListingItem[] {
  return listing.filter((i) => selected.has(i.url));
}

async function sendBasic(): Promise<void> {
  const chosen = selectedItems();
  if (chosen.length === 0) {
    toast("Select at least one product", "error");
    return;
  }
  const button = $<HTMLButtonElement>("send-basic");
  setBusy(button, true);
  try {
    const now = new Date().toISOString();
    const drafts = chosen.map((item) => {
      const minimal: ExtractedProduct = {
        title: item.title,
        url: item.url,
        images: item.image ? [{ url: item.image, position: 0 }] : [],
        connector: detection?.adapter ?? "generic",
        extraction_method: "dom",
        extracted_at: now,
        source_name: safeHost(item.url),
        ...(item.price !== undefined ? { price: item.price } : {}),
        ...(item.currency ? { currency: item.currency } : {}),
        ...(item.external_id ? { external_id: item.external_id } : {}),
      };
      return { url: item.url, title: item.title, product: minimal };
    });
    const response = await send<{ stats: QueueStats }>({ type: "START_QUEUE", drafts });
    toast(`${response.stats.sent} sent · ${response.stats.failed} failed · ${response.stats.skipped} skipped`, response.stats.failed > 0 ? "error" : "success");
    selectTab("activity");
    await refreshActivity();
  } catch (err) {
    toast(err instanceof Error ? err.message : "Submission failed", "error");
  } finally {
    setBusy(button, false);
    updateSendButtons();
  }
}

async function queueUrls(): Promise<void> {
  const chosen = selectedItems();
  if (chosen.length === 0) {
    toast("Select at least one product", "error");
    return;
  }
  const button = $<HTMLButtonElement>("queue-urls");
  setBusy(button, true);
  try {
    const response = await send<{ sessionId: string; accepted: number }>({
      type: "ENQUEUE_URLS",
      urls: chosen.map((i) => i.url),
    });
    toast(`${response.accepted} URLs queued for backend extraction`, "success");
    selectTab("activity");
    await refreshActivity();
  } catch (err) {
    toast(
      err instanceof Error ? `${err.message}. This site may require browser extraction.` : "Queue failed",
      "error",
    );
  } finally {
    setBusy(button, false);
    updateSendButtons();
  }
}

function safeHost(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./, "");
  } catch {
    return "";
  }
}

// --------------------------------------------------------------- activity ---

function renderProgress(stats: QueueStats): void {
  const processed = stats.sent + stats.failed + stats.skipped + stats.canceled;
  const pct = stats.total > 0 ? Math.round((processed / stats.total) * 100) : 0;
  $("progress-bar").style.width = `${pct}%`;
  $("progress-count").textContent = stats.total === 0 ? "Idle" : `${processed}/${stats.total}`;
  $("progress-detail").textContent =
    stats.total === 0
      ? "No batch has run in this session."
      : `${stats.sent} sent · ${stats.failed} failed · ${stats.skipped} skipped${stats.paused ? " · paused" : ""}`;
  const actions = $("progress-actions");
  const active = stats.total > 0 && (stats.pending > 0 || stats.running || stats.paused);
  actions.hidden = !active;
  $("resume-btn").hidden = !stats.paused;
  $("pause-btn").hidden = stats.paused || stats.done;
  if (!active) {
    $("pause-btn").hidden = true;
    $("resume-btn").hidden = true;
  }
}

function renderHistory(history: HistoryEntry[]): void {
  const list = $("history-list");
  list.innerHTML = "";
  if (history.length === 0) {
    const empty = document.createElement("p");
    empty.className = "muted tiny";
    empty.textContent = "No submissions yet.";
    list.appendChild(empty);
    return;
  }
  history.slice(0, 20).forEach((entry) => {
    const row = document.createElement("div");
    row.className = "listing-row";
    const dot = document.createElement("span");
    dot.className = "dot";
    dot.style.background = entry.status === "sent" ? "#059669" : entry.status === "skipped" ? "#f59e0b" : "#dc2626";
    const meta = document.createElement("div");
    meta.className = "meta";
    const title = document.createElement("strong");
    title.textContent = entry.title;
    const sub = document.createElement("span");
    sub.className = "price";
    sub.textContent = `${entry.status} · ${new Date(entry.at).toLocaleTimeString()}`;
    meta.append(title, sub);
    row.append(dot, meta);
    list.appendChild(row);
  });
}

async function refreshActivity(): Promise<void> {
  if (!auth || $("main-view").hidden) return;
  try {
    const [queueResponse, historyResponse] = await Promise.all([
      send<{ stats: QueueStats }>({ type: "QUEUE_STATUS" }),
      send<{ history: HistoryEntry[] }>({ type: "GET_HISTORY" }),
    ]);
    renderProgress(queueResponse.stats);
    renderHistory(historyResponse.history);
  } catch {
    /* background may be restarting; next tick retries */
  }
}

// ------------------------------------------------------------------ events ---

$("login-form").addEventListener("submit", (event) => {
  event.preventDefault();
  void (async () => {
    const errorEl = $("login-error");
    errorEl.hidden = true;
    const button = $<HTMLButtonElement>("login-submit");
    button.disabled = true;
    try {
      const baseUrl = $<HTMLInputElement>("login-base-url").value.trim();
      const email = $<HTMLInputElement>("login-email").value.trim();
      const password = $<HTMLInputElement>("login-password").value;
      const deviceLabel = $<HTMLInputElement>("login-device").value.trim() || "Chrome extension";
      const response = await send<{ auth: AuthState }>({
        type: "LOGIN",
        baseUrl,
        email,
        password,
        deviceLabel,
        browser: browserName(),
        totpCode: $<HTMLInputElement>("login-totp").value.trim() || undefined,
      });
      auth = response.auth;
      $<HTMLInputElement>("login-password").value = "";
      $<HTMLInputElement>("login-totp").value = "";
      await showMain();
      selectTab(detection?.kind === "product" ? "product" : "listing");
    } catch (err) {
      errorEl.textContent = err instanceof Error ? err.message : "Sign-in failed";
      errorEl.hidden = false;
    } finally {
      button.disabled = false;
    }
  })();
});

function browserName(): string {
  const ua = navigator.userAgent;
  if (ua.includes("Edg/")) return "Edge";
  if (ua.includes("Brave")) return "Brave";
  if (ua.includes("OPR/")) return "Opera";
  return "Chrome";
}

document.querySelectorAll<HTMLButtonElement>(".tab").forEach((tab) => {
  tab.addEventListener("click", () => {
    const name = tab.dataset.tab;
    if (name === "product" || name === "listing" || name === "activity") selectTab(name);
  });
});

$("extract-btn").addEventListener("click", () => void extractCurrentProduct());
$("rescan-btn").addEventListener("click", () => void extractCurrentProduct());
$("submit-product").addEventListener("click", () => void submitProduct());
$("scan-btn").addEventListener("click", () => void scanListing($<HTMLInputElement>("auto-scroll").checked));
$("send-basic").addEventListener("click", () => void sendBasic());
$("queue-urls").addEventListener("click", () => void queueUrls());
$("refresh-history").addEventListener("click", () => void refreshActivity());
$("open-options").addEventListener("click", () => void send({ type: "OPEN_OPTIONS" }));
$("pause-btn").addEventListener("click", () => void send({ type: "PAUSE_QUEUE" }).then(refreshActivity));
$("resume-btn").addEventListener("click", () => void send({ type: "RESUME_QUEUE" }).then(refreshActivity));
$("cancel-btn").addEventListener("click", () => void send({ type: "CANCEL_QUEUE" }).then(refreshActivity));

void init().catch((err) => {
  toast(err instanceof Error ? err.message : "Extension failed to initialise", "error");
});
