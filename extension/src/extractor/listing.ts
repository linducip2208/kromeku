import type { ListingItem } from "../types";
import { absoluteUrl, canonicalUrl, normalizeSpace, parseCount, textOf } from "../lib/dom";
import { parsePrice } from "../lib/money";
import type { SiteAdapter } from "./adapters";

const PRODUCT_PATH = /\/(product|products|item|items|p|dp|produk|barang)\/[^/?#]+/i;
const EXCLUDE_PATH =
  /(\/cart|\/checkout|\/account|\/login|\/register|\/wishlist|\/compare|\/blog|\/news|\/help|\/policy|\/category\/|\/search|\/seller\/|\/shop\/|\/store\/)/i;

const CARD_SELECTORS = [
  "[class*='product-card']",
  "[class*='product-item']",
  "[class*='productCard']",
  "[class*='product_grid']",
  "[class*='product-grid']",
  "[data-testid*='product']",
  "[class*='card']",
  "li",
  "article",
];

export function collectListing(
  doc: Document,
  pageUrl: string,
  adapter: SiteAdapter,
  limit = 200,
): ListingItem[] {
  const base = new URL(pageUrl);
  const anchors = new Set<HTMLAnchorElement>();
  const selectors = adapter.selectors?.productLink ?? [];
  for (const selector of selectors) {
    doc.querySelectorAll(selector).forEach((el) => {
      if (el instanceof HTMLAnchorElement) anchors.add(el);
    });
  }
  if (anchors.size === 0) {
    doc.querySelectorAll("a[href]").forEach((el) => {
      if (el instanceof HTMLAnchorElement) anchors.add(el);
    });
  }

  const seen = new Set<string>();
  const out: ListingItem[] = [];
  for (const anchor of anchors) {
    if (out.length >= limit) break;
    const href = anchor.getAttribute("href");
    if (!href) continue;
    let url: URL;
    try {
      url = new URL(href, pageUrl);
    } catch {
      continue;
    }
    if (!/^https?:$/.test(url.protocol)) continue;
    if (url.hostname !== base.hostname) continue;
    if (EXCLUDE_PATH.test(url.pathname)) continue;
    if (!PRODUCT_PATH.test(url.pathname) && !adapter.productPath?.test(url.pathname)) continue;

    const canonical = canonicalUrl(url.toString(), pageUrl);
    if (seen.has(canonical)) continue;
    const container = findContainer(anchor);
    const title = extractTitle(anchor, container);
    if (!title || title.length < 3) continue;
    seen.add(canonical);

    const priceInfo = extractPrice(container);
    const image = extractImage(container, pageUrl);
    const external = extractExternalId(url);
    const item: ListingItem = { url: canonical, title: title.slice(0, 300) };
    if (priceInfo) {
      item.price = priceInfo.amount;
      item.currency = priceInfo.currency;
    }
    if (image) item.image = image;
    if (external) item.external_id = external;
    out.push(item);
  }
  return out;
}

function findContainer(anchor: HTMLAnchorElement): Element {
  for (const selector of CARD_SELECTORS) {
    const found = anchor.closest(selector);
    if (found && found !== anchor) return found;
  }
  return anchor.parentElement ?? anchor;
}

function extractTitle(anchor: HTMLAnchorElement, container: Element): string {
  const heading = container.querySelector("h1, h2, h3, h4, [class*='name'], [class*='title']");
  const headingText = textOf(heading);
  if (headingText.length >= 3 && headingText.length <= 300) return headingText;
  const img = container.querySelector("img");
  const alt = normalizeSpace(img?.getAttribute("alt"));
  if (alt.length >= 3) return alt;
  const attrTitle = normalizeSpace(anchor.getAttribute("title"));
  if (attrTitle.length >= 3) return attrTitle;
  return textOf(anchor).slice(0, 300);
}

function extractPrice(container: Element): { amount: number; currency: string } | undefined {
  const priceEls = Array.from(
    container.querySelectorAll("[class*='price'], [data-price], [itemprop='price'], [class*='harga']"),
  ).slice(0, 8);
  const exclude = /(old|original|strike|compare|discount|installment)/i;
  for (const el of priceEls) {
    const marker = `${el.getAttribute("class") ?? ""} ${el.getAttribute("data-testid") ?? ""}`;
    if (exclude.test(marker)) continue;
    const parsed = parsePrice(el.getAttribute("data-price") || textOf(el));
    if (parsed.ok && parsed.amount > 0) return { amount: parsed.amount, currency: parsed.currency };
  }
  const text = textOf(container);
  const match = text.match(/(?:Rp|IDR|US\$|\$|€|£|RM|฿|₱|₫|₹)\s?[0-9][0-9.,]{1,}/i);
  if (match) {
    const parsed = parsePrice(match[0]);
    if (parsed.ok && parsed.amount > 0) return { amount: parsed.amount, currency: parsed.currency };
  }
  return undefined;
}

function extractImage(container: Element, pageUrl: string): string | undefined {
  const img = container.querySelector("img");
  if (!img) return undefined;
  const raw =
    img.getAttribute("data-src") ||
    img.getAttribute("data-original") ||
    img.currentSrc ||
    img.getAttribute("src") ||
    "";
  const url = absoluteUrl(raw, pageUrl);
  if (!url || ["logo", "icon", "sprite", "placeholder", "avatar"].some((x) => url.toLowerCase().includes(x))) {
    return undefined;
  }
  return url;
}

function extractExternalId(url: URL): string | undefined {
  const dotted = url.pathname.match(/-i\.(\d+)\.(\d+)/);
  if (dotted?.[2]) return dotted[2];
  const pathMatch = url.pathname.match(/\/(?:product|products|item|items|p|dp)\/([A-Za-z0-9_-]+)/);
  if (pathMatch?.[1]) return pathMatch[1];
  const itemId = url.searchParams.get("itemid") ?? url.searchParams.get("item_id") ?? url.searchParams.get("id");
  return itemId ?? undefined;
}

export function countProductLinks(doc: Document, pageUrl: string, adapter: SiteAdapter): number {
  return collectListing(doc, pageUrl, adapter, 1000).length;
}

/** Scrapes visible price/count badges for listing analytics. */
export function listingSummary(items: ListingItem[]): { count: number; withPrice: number; median?: number } {
  const prices = items
    .map((i) => i.price)
    .filter((p): p is number => typeof p === "number" && p > 0)
    .sort((a, b) => a - b);
  const median = prices.length > 0 ? prices[Math.floor(prices.length / 2)] : undefined;
  return { count: items.length, withPrice: prices.length, median };
}

export { parseCount };
