import { matchAdapter } from "./extractor/adapters";
import { detectPage } from "./extractor/detect";
import { collectListing } from "./extractor/listing";
import { extractProduct, qualityScore } from "./extractor/product";
import { loadSettings } from "./lib/settings";
import { defaultStore } from "./lib/storage";
import { ExtractionError } from "./lib/errors";
import type { Message } from "./messaging";

const store = defaultStore();

async function sleep(ms: number): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, ms));
}

async function autoScroll(maxSteps = 8): Promise<void> {
  let stable = 0;
  let lastHeight = document.body.scrollHeight;
  for (let i = 0; i < maxSteps; i++) {
    window.scrollTo({ top: document.body.scrollHeight, behavior: "instant" as ScrollBehavior });
    await sleep(700);
    const height = document.body.scrollHeight;
    if (height === lastHeight) {
      stable++;
      if (stable >= 2) break;
    } else {
      stable = 0;
      lastHeight = height;
    }
  }
  window.scrollTo({ top: 0, behavior: "instant" as ScrollBehavior });
  await sleep(150);
}

async function settingsAndAdapter() {
  const settings = await loadSettings(store);
  const url = new URL(window.location.href);
  const adapter = matchAdapter(url, document, settings.customRules);
  return { settings, url, adapter };
}

chrome.runtime.onMessage.addListener((message: unknown, _sender, sendResponse) => {
  const msg = message as Message;
  if (!msg || typeof msg.type !== "string") return false;
  void (async () => {
    try {
      switch (msg.type) {
        case "PING": {
          sendResponse({ ok: true });
          return;
        }
        case "DETECT": {
          const { settings, url } = await settingsAndAdapter();
          const detection = detectPage(document, url.toString(), settings.customRules);
          sendResponse({ ok: true, detection, url: url.toString(), title: document.title });
          return;
        }
        case "EXTRACT_PRODUCT": {
          const { url, adapter } = await settingsAndAdapter();
          const product = extractProduct(document, url.toString(), adapter);
          sendResponse({ ok: true, product, qualityScore: qualityScore(product) });
          return;
        }
        case "COLLECT_LISTING": {
          if (msg.autoScroll) await autoScroll();
          const { url, adapter } = await settingsAndAdapter();
          const items = collectListing(document, url.toString(), adapter);
          sendResponse({ ok: true, items });
          return;
        }
        default:
          sendResponse({ ok: false, error: "Unsupported content-script message" });
      }
    } catch (err) {
      sendResponse({
        ok: false,
        error: err instanceof Error ? err.message : "Extraction failed",
        code: err instanceof ExtractionError ? err.code : undefined,
      });
    }
  })();
  return true;
});
