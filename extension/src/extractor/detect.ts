import type { CustomRules, Detection, PageKind } from "../types";
import { isType, jsonLdNodes, meta, textOf } from "../lib/dom";
import { parsePrice } from "../lib/money";
import { adapterByKey, isBlockedPage, matchAdapter, type SiteAdapter } from "./adapters";
import { collectListing } from "./listing";

const PRODUCT_PATH = /\/(product|products|item|items|p|dp|produk|barang)\/[^/?#]+/i;
const SEARCH_PARAMS = ["q", "query", "search", "keyword", "keywords", "kata", "s"];

export function detectPage(doc: Document, pageUrl: string, customRules: CustomRules[] = []): Detection {
  let url: URL;
  try {
    url = new URL(pageUrl);
  } catch {
    return unsupported("generic", "Generic Website");
  }
  if (isBlockedPage(url)) {
    return unsupported("generic", "Generic Website", "This page cannot be read by extensions");
  }
  const adapter = matchAdapter(url, doc, customRules);
  const links = collectListing(doc, pageUrl, adapter, 60);
  const productLinks = links.length;
  const reasons: string[] = [];
  const hasJsonLdProduct = jsonLdNodes(doc).some((n) => isType(n, "Product"));
  if (hasJsonLdProduct) reasons.push("schema.org Product data");
  const h1 = textOf(doc.querySelector("h1"));
  const detectedPrice = detectVisiblePrice(doc);
  const hasProductData = hasJsonLdProduct || (!!h1 && detectedPrice !== undefined);
  if (h1) reasons.push("product heading");
  if (detectedPrice !== undefined) reasons.push("visible price");
  if (productLinks >= 4) reasons.push(`${productLinks} product links`);

  const pathIsProduct = PRODUCT_PATH.test(url.pathname) || !!adapter.productPath?.test(url.pathname);
  const isSearch = SEARCH_PARAMS.some((p) => url.searchParams.has(p));
  const isStore = /\/(shop|store|stores|seller|sellers|toko|merchant|brand)\//i.test(url.pathname);
  const isCategory = /\/(category|categories|kategori|collections?)\//i.test(url.pathname);
  const breadcrumb = !!doc.querySelector("nav[aria-label*='breadcrumb'], [class*='breadcrumb']");

  let kind: PageKind = "unsupported";
  let confidence = 0.3;
  if (hasProductData && (pathIsProduct || !productLinks || (h1 && detectedPrice))) {
    kind = "product";
    confidence = hasJsonLdProduct ? 0.98 : 0.8;
  } else if (isSearch && productLinks >= 2) {
    kind = "search";
    confidence = 0.85;
  } else if (isStore && productLinks >= 2) {
    kind = "store";
    confidence = 0.8;
  } else if (isCategory && productLinks >= 2) {
    kind = "category";
    confidence = 0.8;
  } else if (productLinks >= 4) {
    kind = "listing";
    confidence = breadcrumb ? 0.78 : 0.65;
  } else if (productLinks >= 1 && !hasProductData) {
    kind = "listing";
    confidence = 0.45;
    reasons.push("few product links detected");
  }

  return {
    kind,
    adapter: adapter.key,
    adapterName: adapter.name,
    confidence,
    reasons,
    productLinks,
    hasProductData,
    pagination: hasPagination(doc),
    infiniteScroll: hasInfiniteScroll(doc),
    lazyImages: doc.querySelectorAll("img[data-src], img[data-lazy-src], img[data-original]").length,
  };
}

function detectVisiblePrice(doc: Document): number | undefined {
  const text = textOf(doc.querySelector("[class*='price'], [itemprop='price'], [data-testid*='price']"));
  const parsed = parsePrice(text);
  if (parsed.ok && parsed.amount > 0) return parsed.amount;
  const metaPrice = doc.querySelector("meta[property='product:price:amount']")?.getAttribute("content");
  if (metaPrice) {
    const p = parsePrice(metaPrice);
    if (p.ok) return p.amount;
  }
  return undefined;
}

export function hasPagination(doc: Document): boolean {
  const selectors = [
    "a[rel='next']",
    "[class*='pagination'] a",
    "nav[aria-label*='pagination'] a",
    "[data-testid*='pagination']",
    "a[aria-label*='next' i]",
  ];
  return selectors.some((s) => doc.querySelector(s) !== null);
}

export function hasInfiniteScroll(doc: Document): boolean {
  if (doc.querySelector("[class*='infinite-scroll'], [data-testid*='infinite'], [class*='load-more']")) return true;
  return doc.querySelectorAll("img[data-src]").length >= 8;
}

function unsupported(adapter: string, adapterName: string, reason?: string): Detection {
  return {
    kind: "unsupported",
    adapter,
    adapterName,
    confidence: 1,
    reasons: reason ? [reason] : [],
    productLinks: 0,
    hasProductData: false,
    pagination: false,
    infiniteScroll: false,
    lazyImages: 0,
  };
}

export function detectionLabel(kind: PageKind): string {
  switch (kind) {
    case "product":
      return "Product page";
    case "listing":
      return "Product listing";
    case "search":
      return "Search results";
    case "store":
      return "Store page";
    case "category":
      return "Category page";
    default:
      return "Unsupported page";
  }
}

export { adapterByKey };
