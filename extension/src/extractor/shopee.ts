import type { ExtractedProduct, ProductVariant } from "../types";
import { normalizeSpace } from "../lib/dom";
import { parsePrice } from "../lib/money";

/**
 * Shopee-specific reader for public product pages.
 *
 * Shopee renders most product data from an embedded state island. This module
 * reads that island when it is present and never attempts to bypass a challenge,
 * login wall or bot check.
 */

export interface ShopeeIds {
  shopId?: string;
  itemId?: string;
}

const CHALLENGE_MARKERS = [
  "verify you are human",
  "unusual traffic",
  "captcha",
  "access denied",
  "please complete the verification",
  "not available in your region",
  "halaman ini tidak tersedia",
];

export function shopeeIds(url: string): ShopeeIds {
  const out: ShopeeIds = {};
  let path = url;
  try {
    path = new URL(url).pathname;
  } catch {
    /* keep raw */
  }
  const dotted = path.match(/-i\.(\d+)\.(\d+)/);
  if (dotted) {
    out.shopId = dotted[1];
    out.itemId = dotted[2];
    return out;
  }
  const slash = path.match(/\/product\/(\d+)\/(\d+)/);
  if (slash) {
    out.shopId = slash[1];
    out.itemId = slash[2];
  }
  return out;
}

export function shopeeChallenge(doc: Document): boolean {
  const text = (doc.body?.textContent ?? "").toLowerCase();
  return CHALLENGE_MARKERS.some((marker) => text.includes(marker));
}

function parseScriptJson(raw: string): unknown {
  const trimmed = raw.trim().replace(/;$/, "");
  if (!trimmed) return null;
  try {
    return JSON.parse(trimmed);
  } catch {
    return null;
  }
}

function embeddedStates(doc: Document): unknown[] {
  const states: unknown[] = [];
  for (const script of Array.from(doc.querySelectorAll("script"))) {
    const text = script.textContent ?? "";
    if (!text || text.length > 4_000_000) continue;
    if (script.id === "__NEXT_DATA__" || script.type === "application/json") {
      const parsed = parseScriptJson(text);
      if (parsed) states.push(parsed);
      continue;
    }
    const match = text.match(/(?:window\.)?__(?:INITIAL_STATE|PRELOADED_STATE|NEXT_DATA)__\s*=\s*(\{[\s\S]*\})\s*;?\s*$/);
    if (match?.[1]) {
      const parsed = parseScriptJson(match[1]);
      if (parsed) states.push(parsed);
    }
  }
  return states;
}

interface ItemLike {
  name?: string;
  description?: string;
  price?: number;
  price_min?: number;
  price_max?: number;
  price_before_discount?: number;
  original_price?: number;
  stock?: number;
  current_stock?: number;
  historical_sold?: number;
  sold?: number;
  item_id?: number | string;
  itemid?: number | string;
  shop_id?: number | string;
  shopid?: number | string;
  shop_name?: string;
  images?: unknown[];
  image?: string;
  tier_variations?: { name?: string; options?: unknown[] }[];
  models?: ShopeeModel[];
  item_rating?: { rating_star?: number; rating_count?: number[] };
  categories?: { display_name?: string; catid?: number }[];
}

interface ShopeeModel {
  name?: string;
  model_name?: string;
  modelid?: number | string;
  price?: number;
  price_before_discount?: number;
  original_price?: number;
  stock?: number;
  current_stock?: number;
}

function isItemLike(value: unknown): value is ItemLike {
  if (!value || typeof value !== "object") return false;
  const obj = value as Record<string, unknown>;
  const hasId = "itemid" in obj || "item_id" in obj;
  const hasName = typeof obj.name === "string" || typeof obj.title === "string";
  const hasPrice = "price" in obj || "price_min" in obj || "price_max" in obj;
  return hasId && hasName && hasPrice;
}

function findItem(root: unknown, depth = 0, budget = { nodes: 0 }): ItemLike | null {
  if (!root || typeof root !== "object" || depth > 14 || budget.nodes > 60_000) return null;
  budget.nodes++;
  if (isItemLike(root)) return root;
  if (Array.isArray(root)) {
    for (const value of root.slice(0, 100)) {
      const found = findItem(value, depth + 1, budget);
      if (found) return found;
    }
    return null;
  }
  const obj = root as Record<string, unknown>;
  for (const key of ["item", "product", "data", "props", "pageProps", "initialState", "item_data"]) {
    if (key in obj) {
      const found = findItem(obj[key], depth + 1, budget);
      if (found) return found;
    }
  }
  for (const value of Object.values(obj)) {
    if (value && typeof value === "object") {
      const found = findItem(value, depth + 1, budget);
      if (found) return found;
    }
  }
  return null;
}

function shopeeItem(doc: Document): ItemLike | null {
  for (const state of embeddedStates(doc)) {
    const found = findItem(state);
    if (found) return found;
  }
  return null;
}

function numberValue(value: unknown): number | undefined {
  const n = typeof value === "number" ? value : Number.parseFloat(String(value ?? ""));
  return Number.isFinite(n) && n > 0 ? n : undefined;
}

function visiblePriceConfirms(value: number, doc: Document): boolean {
  const text = normalizeSpace(doc.body?.textContent ?? "");
  const matches = text.match(/Rp\s?([0-9][0-9.]{2,})/g) ?? [];
  for (const match of matches.slice(0, 60)) {
    const parsed = parsePrice(match);
    if (!parsed.ok || parsed.amount <= 0) continue;
    if (Math.abs(parsed.amount - value) / Math.max(parsed.amount, 1) < 0.01) return true;
  }
  return false;
}

function normalizeMicroUnits(value: number | undefined, currency: string, doc: Document): { value?: number; scale: number } {
  if (value === undefined) return { scale: 1 };
  if (currency !== "IDR" || value < 1_000_000) return { value, scale: 1 };
  const scaled = value / 100_000;
  if (visiblePriceConfirms(scaled, doc)) return { value: scaled, scale: 1 / 100_000 };
  return { value, scale: 1 };
}

function variantList(item: ItemLike, scale: number): ProductVariant[] {
  const models = item.models ?? [];
  if (!models.length) return [];
  const tiers = (item.tier_variations ?? []).filter((tier) => tier?.name && Array.isArray(tier.options));
  const out: ProductVariant[] = [];
  for (const model of models) {
    const name = normalizeSpace(model.name ?? model.model_name ?? "");
    const attributes: Record<string, string> = {};
    const parts = name.split(",").map((part) => part.trim());
    if (tiers.length > 0 && parts.length === tiers.length) {
      tiers.forEach((tier, index) => {
        if (tier.name && parts[index]) attributes[String(tier.name)] = parts[index]!;
      });
    } else if (name) {
      attributes["Variant"] = name;
    }
    const variant: ProductVariant = {};
    if (model.modelid !== undefined) variant.external_id = String(model.modelid);
    if (name) variant.title = name;
    if (Object.keys(attributes).length > 0) variant.attributes = attributes;
    const price = numberValue(model.price);
    if (price !== undefined) variant.price = Math.round(price * scale * 100) / 100;
    const original = numberValue(model.price_before_discount ?? model.original_price);
    if (original !== undefined && price !== undefined && original > price) {
      variant.original_price = Math.round(original * scale * 100) / 100;
    }
    const stock = model.stock ?? model.current_stock;
    if (typeof stock === "number" && stock >= 0) variant.stock = stock;
    out.push(variant);
  }
  return out;
}

export interface ShopeeExtract {
  product: Partial<ExtractedProduct>;
  warnings: string[];
}

/** Reads a Shopee product page. Returns only fields the page actually exposes. */
export function extractShopeeProduct(doc: Document, pageUrl: string): ShopeeExtract {
  const warnings: string[] = [];
  const ids = shopeeIds(pageUrl);
  const item = shopeeItem(doc);
  const product: Partial<ExtractedProduct> = {};
  if (ids.itemId) product.external_id = ids.itemId;
  if (!item) {
    if (ids.itemId) warnings.push("Shopee item id read from the URL; product state was not embedded in the page");
    return { product, warnings };
  }
  const title = normalizeSpace(item.name ?? "");
  if (title) product.title = title.slice(0, 500);
  const description = normalizeSpace(item.description ?? "");
  if (description) product.description = description.slice(0, 60000);

  const currency = "IDR";
  const top = normalizeMicroUnits(numberValue(item.price_min ?? item.price), currency, doc);
  if (top.value !== undefined) product.price = Math.round(top.value * 100) / 100;
  product.currency = currency;
  const originalRaw = numberValue(item.price_before_discount ?? item.original_price);
  if (originalRaw !== undefined) {
    const original = Math.round(originalRaw * top.scale * 100) / 100;
    if (product.price === undefined || original > product.price) product.original_price = original;
  }
  const stock = item.stock ?? item.current_stock;
  if (typeof stock === "number" && stock >= 0) product.stock = stock;
  const sold = item.historical_sold ?? item.sold;
  if (typeof sold === "number" && sold >= 0) product.sold_count = sold;
  const rating = item.item_rating?.rating_star;
  if (typeof rating === "number" && rating > 0) product.rating = Math.round(rating * 100) / 100;
  const reviewCount = item.item_rating?.rating_count?.[0];
  if (typeof reviewCount === "number" && reviewCount >= 0) product.review_count = reviewCount;
  if (item.shop_name) product.seller_name = normalizeSpace(item.shop_name);
  if (ids.shopId) product.attributes = { ...(product.attributes ?? {}), "Shopee shop id": ids.shopId };
  if (ids.itemId) product.attributes = { ...(product.attributes ?? {}), "Shopee item id": ids.itemId };

  const images: { url: string; position: number }[] = [];
  for (const image of item.images ?? []) {
    if (typeof image === "string" && /^https?:/i.test(image) && !images.some((x) => x.url === image)) {
      images.push({ url: image, position: images.length });
    }
  }
  if (images.length > 0) product.images = images;

  const variants = variantList(item, top.scale);
  if (variants.length > 0) {
    product.variants = variants;
    if (!product.price && variants[0]?.price !== undefined) product.price = variants[0].price;
  }
  if (product.variants && product.variants.length > 1) {
    warnings.push(`Shopee embedded state exposed ${product.variants.length} variants`);
  }
  return { product, warnings };
}
