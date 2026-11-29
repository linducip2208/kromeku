import type { ExtractedProduct, ProductImage, ProductVariant } from "../types";
import {
  absoluteUrl,
  cssText,
  firstMatch,
  isType,
  jsonLdNodes,
  jsonNumber,
  jsonString,
  meta,
  metaAll,
  normalizeSpace,
  objects,
  parseCount,
  stripHtml,
  textOf,
  type JsonLdNode,
} from "../lib/dom";
import { detectCurrency, parsePrice, roundPrice } from "../lib/money";
import type { SiteAdapter } from "./adapters";
import { extractShopeeProduct, shopeeChallenge } from "./shopee";
import { ExtractionError } from "../lib/errors";

export interface BuildOptions {
  now?: Date;
}

const ZERO_STOCK = /(stok\s*habis|habis|out\s*of\s*stock|sold\s*out|tidak\s*tersedia|unavailable)/i;
const IN_STOCK = /(stok\s*tersedia|in\s*stock|tersedia|ready\s*stock)/i;
const RATING_RE = /\b([0-5](?:[.,][0-9]))\s*(?:\/\s*5|dari\s*5|of\s*5|bintang|\u2605)/i;
const REVIEW_RE = /([0-9][0-9.,\s]*(?:rb|jt|k|m)?)\s*(?:ulasan|review|penilaian|ratings?)/i;
const SOLD_RE = /([0-9][0-9.,\s]*(?:rb|jt|k|m)?)\s*(?:terjual|sold|terlaris)/i;

class Builder {
  readonly product: ExtractedProduct;
  readonly warnings: string[] = [];
  private methods: string[] = [];
  private structured = false;

  constructor(
    private readonly doc: Document,
    private readonly pageUrl: string,
    private readonly adapter: SiteAdapter,
    now: Date,
  ) {
    this.product = {
      title: "",
      url: pageUrl,
      images: [],
      connector: adapter.key,
      extraction_method: "dom",
      extracted_at: now.toISOString(),
      source_name: safeHost(pageUrl),
    };
  }

  warn(message: string): void {
    if (!this.warnings.includes(message) && this.warnings.length < 20) this.warnings.push(message);
  }

  method(name: string): void {
    if (!this.methods.includes(name)) this.methods.push(name);
  }

  setTitle(value: string): void {
    if (this.product.title) return;
    const t = normalizeSpace(value);
    if (t.length >= 2) this.product.title = t.slice(0, 500);
  }

  setDescription(value: string): void {
    if (this.product.description) return;
    const t = stripHtml(value).slice(0, 60000);
    if (t.length >= 10) this.product.description = t;
  }

  setPrice(value: number | undefined, currency?: string): void {
    if (this.product.price !== undefined || value === undefined || !Number.isFinite(value) || value <= 0) return;
    const cur = (currency ?? "").toUpperCase();
    this.product.price = roundPrice(value, cur || this.product.currency || "");
    if (!this.product.currency && cur.length === 3) this.product.currency = cur;
  }

  setOriginal(value: number | undefined): void {
    if (this.product.original_price !== undefined || value === undefined || value <= 0) return;
    if (this.product.price !== undefined && value <= this.product.price) return;
    this.product.original_price = roundPrice(value, this.product.currency ?? "");
  }

  addImage(raw: string, alt = ""): void {
    if (!raw || this.product.images.length >= 30) return;
    const url = absoluteUrl(raw, this.pageUrl);
    if (!url || !/^https?:/i.test(url)) return;
    const lower = url.toLowerCase();
    if (["logo", "icon", "sprite", "placeholder", "avatar", "badge", "pixel", "1x1", ".svg"].some((x) => lower.includes(x))) return;
    if (this.product.images.some((i) => i.url === url)) return;
    this.product.images.push({ url, alt: alt.slice(0, 200), position: this.product.images.length });
  }

  addAttr(name: string, value: string): void {
    const k = normalizeSpace(name).replace(/:$/, "");
    const v = normalizeSpace(value);
    if (!k || !v || k.length > 190 || v.length > 1000) return;
    this.product.attributes ??= {};
    if (!(k in this.product.attributes) && Object.keys(this.product.attributes).length < 60) {
      this.product.attributes[k] = v;
    }
  }

  setStockStatus(value: string): void {
    const v = value.toLowerCase();
    if (/(outofstock|out_of_stock|soldout|sold_out|discontinued)/.test(v)) {
      this.product.stock_status = "out_of_stock";
      this.product.stock ??= 0;
    } else if (/preorder|presale/.test(v)) {
      this.product.stock_status = "preorder";
    } else if (/backorder/.test(v)) {
      this.product.stock_status = "backorder";
    } else if (/(instock|in_stock|available)/.test(v)) {
      this.product.stock_status ??= "in_stock";
    }
  }

  applyJsonLd(): void {
    const nodes = jsonLdNodes(this.doc);
    const products = nodes.filter((n) => isType(n, "Product"));
    if (products.length === 0) return;
    const best = products
      .map((n) => ({ n, score: productScore(n) }))
      .sort((a, b) => b.score - a.score)[0]?.n;
    if (!best) return;
    this.structured = true;

    this.setTitle(jsonString(best, "name"));
    this.setDescription(jsonString(best, "description"));
    if (!this.product.sku) this.product.sku = jsonString(best, "sku") || undefined;
    if (!this.product.category) this.product.category = jsonString(best, "category") || undefined;
    if (!this.product.brand) this.product.brand = brandName(best) || undefined;
    imagesFromJsonLd(this, best);
    this.method(productScore(best) > 0 ? "jsonld" : "dom");

    const offers = objects(best, "offers");
    const primary = offers[0];
    if (primary) {
      const price = jsonNumber(primary, "price", "lowPrice");
      if (price !== undefined) {
        this.setPrice(price, jsonString(primary, "priceCurrency"));
        this.method("jsonld");
      }
      if (isType(primary, "AggregateOffer")) {
        const high = jsonNumber(primary, "highPrice");
        if (high !== undefined && this.product.price !== undefined && high > this.product.price) {
          this.addAttr("Price range", `${jsonString(primary, "priceCurrency")} ${high}`);
        }
      }
      this.setStockStatus(jsonString(primary, "availability"));
      const seller = objects(primary, "seller")[0] ?? objects(primary, "offeredBy")[0];
      if (seller) {
        if (!this.product.seller_name) this.product.seller_name = jsonString(seller, "name") || undefined;
        const sellerUrl = jsonString(seller, "url");
        if (sellerUrl) this.product.seller_url = absoluteUrl(sellerUrl, this.pageUrl);
      }
      const shipping = objects(primary, "shippingDetails")[0];
      if (shipping && !this.product.shipping_info) {
        this.product.shipping_info = jsonString(shipping, "description").slice(0, 255) || undefined;
      }
      if (offers.length > 1) {
        const variants: ProductVariant[] = [];
        for (const offer of offers) {
          const variant: ProductVariant = {
            external_id: jsonString(offer, "sku") || undefined,
            sku: jsonString(offer, "sku") || undefined,
            title: jsonString(offer, "name") || undefined,
          };
          const price = jsonNumber(offer, "price");
          if (price !== undefined) variant.price = price;
          if (jsonString(offer, "availability")) {
            variant.stock = /outofstock/i.test(jsonString(offer, "availability")) ? 0 : 1;
          }
          if (variant.title || variant.sku) variants.push(variant);
        }
        if (variants.length > 0) this.product.variants = variants;
      }
    }
    const agg = objects(best, "aggregateRating")[0];
    if (agg) {
      const rating = jsonNumber(agg, "ratingValue");
      if (rating !== undefined && rating >= 0 && rating <= 5) this.product.rating = rating;
      const reviews = jsonNumber(agg, "reviewCount", "ratingCount");
      if (reviews !== undefined) this.product.review_count = Math.round(reviews);
    }
    for (const prop of objects(best, "additionalProperty")) {
      this.addAttr(jsonString(prop, "name"), jsonString(prop, "value"));
    }
    for (const key of ["color", "size", "material", "pattern", "model", "weight"]) {
      const v = jsonString(best, key);
      if (v) this.addAttr(key, v);
    }
  }

  applyMicrodata(): void {
    const root = this.doc.querySelector('[itemtype*="schema.org/Product"]');
    if (!root) return;
    this.structured = true;
    const prop = (name: string): string => microProp(root, name);
    this.setTitle(prop("name"));
    this.setDescription(prop("description"));
    if (!this.product.sku) this.product.sku = prop("sku") || undefined;
    if (!this.product.category) this.product.category = prop("category") || undefined;
    if (!this.product.brand) this.product.brand = prop("brand") || undefined;
    const image = prop("image");
    if (image) this.addImage(image);
    const price = prop("price");
    if (price) {
      const parsed = parsePrice(price);
      if (parsed.ok) this.setPrice(parsed.amount, parsed.currency);
    }
    const cur = prop("priceCurrency");
    if (cur && !this.product.currency) this.product.currency = cur.toUpperCase();
    const avail = prop("availability");
    if (avail) this.setStockStatus(avail);
    const rating = prop("ratingValue");
    if (rating) {
      const n = Number.parseFloat(rating.replace(",", "."));
      if (Number.isFinite(n) && n >= 0 && n <= 5) this.product.rating = n;
    }
    const reviews = prop("reviewCount");
    if (reviews) {
      const n = parseCount(reviews);
      if (n !== undefined) this.product.review_count = n;
    }
    this.method("microdata");
  }

  applyOpenGraph(): void {
    let applied = false;
    const title = meta(this.doc, ["og:title", "twitter:title"]);
    if (title) {
      const before = this.product.title;
      this.setTitle(title);
      applied = applied || this.product.title !== before;
    }
    const desc = meta(this.doc, ["og:description", "twitter:description", "description"]);
    if (desc) {
      const before = this.product.description;
      this.setDescription(desc);
      applied = applied || this.product.description !== before;
    }
    for (const img of metaAll(this.doc, ["og:image", "og:image:secure_url", "twitter:image"])) {
      const before = this.product.images.length;
      this.addImage(img);
      applied = applied || this.product.images.length !== before;
    }
    const priceRaw = meta(this.doc, ["product:price:amount", "og:price:amount"]);
    if (priceRaw) {
      const parsed = parsePrice(priceRaw);
      if (parsed.ok) {
        const before = this.product.price;
        this.setPrice(parsed.amount, meta(this.doc, ["product:price:currency", "og:price:currency"]) || parsed.currency);
        applied = applied || (before === undefined && this.product.price !== undefined);
      }
    }
    const cur = meta(this.doc, ["product:price:currency", "og:price:currency"]);
    if (cur && !this.product.currency) this.product.currency = cur.toUpperCase();
    const brand = meta(this.doc, ["product:brand", "og:brand"]);
    if (brand && !this.product.brand) {
      this.product.brand = brand;
      applied = true;
    }
    const cat = meta(this.doc, ["product:category"]);
    if (cat && !this.product.category) {
      this.product.category = cat;
      applied = true;
    }
    const avail = meta(this.doc, ["product:availability", "og:availability"]);
    if (avail) {
      this.setStockStatus(avail);
      applied = true;
    }
    if (applied) this.method("opengraph");
  }

  applyDom(): void {
    const sel = this.adapter.selectors ?? {};
    if (!this.product.title || this.product.title.length < 3) {
      this.setTitle(cssText(this.doc, sel.title));
      if (!this.product.title) {
        for (const s of ["h1", "[itemprop='name']", "#product-title", ".product-title"]) {
          const t = textOf(this.doc.querySelector(s));
          if (t.length >= 3 && t.length <= 500) {
            this.setTitle(t);
            break;
          }
        }
      }
      if (!this.product.title) this.setTitle(textOf(this.doc.querySelector("title")));
    }
    if (this.product.price === undefined) {
      const fromSelectors = cssText(this.doc, sel.price);
      if (fromSelectors) {
        const parsed = parsePrice(fromSelectors);
        if (parsed.ok) this.setPrice(parsed.amount, parsed.currency);
      }
    }
    if (this.product.price === undefined) this.domPrice();
    if (this.product.original_price === undefined) {
      const origSel = cssText(this.doc, sel.originalPrice);
      if (origSel) {
        const parsed = parsePrice(origSel);
        if (parsed.ok) this.setOriginal(parsed.amount);
      }
    }
    if (this.product.original_price === undefined) {
      for (const el of Array.from(this.doc.querySelectorAll("del, s, strike, [class*='old-price'], [class*='original-price'], [class*='compare-price']")).slice(0, 10)) {
        const parsed = parsePrice(textOf(el));
        if (parsed.ok) {
          this.setOriginal(parsed.amount);
          break;
        }
      }
    }
    if (!this.product.description) {
      this.setDescription(cssText(this.doc, sel.description));
      if (!this.product.description) {
        for (const s of ["#description", ".product-description", "[class*='description']", "[id*='description']", "article"]) {
          const t = textOf(this.doc.querySelector(s));
          if (t.length >= 30) {
            this.setDescription(t);
            break;
          }
        }
      }
    }
    if (this.product.images.length === 0) {
      for (const s of sel.images ?? []) {
        this.doc.querySelectorAll(s).forEach((el) => {
          if (el instanceof HTMLImageElement) this.addImage(el.currentSrc || el.src || el.getAttribute("data-src") || "", el.alt);
        });
      }
      if (this.product.images.length === 0) this.domImages();
    }
    if (!this.product.brand) {
      this.product.brand = cssText(this.doc, sel.brand) || undefined;
    }
    if (!this.product.category) {
      this.product.category = cssText(this.doc, sel.category) || breadcrumb(this.doc);
    }
    if (!this.product.seller_name) {
      this.product.seller_name =
        cssText(this.doc, sel.seller) ||
        cssText(this.doc, ["[itemprop='seller']", "[class*='seller']", "[class*='store-name']", "[class*='shop-name']"]) ||
        undefined;
    }
    if (!this.product.sku) {
      this.product.sku =
        cssText(this.doc, sel.sku) ||
        (this.doc.querySelector("meta[itemprop='sku']")?.getAttribute("content") ?? "") ||
        undefined;
    }
    if (this.product.stock_status === undefined && this.product.stock === undefined) {
      const stockText = cssText(this.doc, sel.stock);
      if (stockText) {
        if (ZERO_STOCK.test(stockText)) {
          this.product.stock_status = "out_of_stock";
          this.product.stock ??= 0;
        } else if (IN_STOCK.test(stockText)) this.product.stock_status = "in_stock";
      }
    }
    this.attributes();
    this.badges(sel.rating, sel.reviewCount, sel.soldCount);
    this.stockFromText();
    this.method("dom");
  }

  private domPrice(): void {
    const exclude = /(old|original|strike|compare|list|cross|discount|installment|shipping|ongkir)/i;
    const candidates = Array.from(
      this.doc.querySelectorAll("[itemprop='price'], [data-testid*='price'], [data-price], [class*='price'], [id*='price'], meta[property='product:price:amount']"),
    ).slice(0, 120);
    for (const el of candidates) {
      if (el.tagName === "META") {
        const parsed = parsePrice(el.getAttribute("content"));
        if (parsed.ok) {
          this.setPrice(parsed.amount, parsed.currency);
          return;
        }
        continue;
      }
      const marker = `${el.getAttribute("class") ?? ""} ${el.getAttribute("data-testid") ?? ""} ${el.id}`;
      if (exclude.test(marker)) continue;
      const raw = el.getAttribute("data-price") || el.getAttribute("content") || textOf(el);
      if (!raw || raw.length > 120) continue;
      const parsed = parsePrice(raw);
      if (parsed.ok && parsed.amount > 0) {
        this.setPrice(parsed.amount, parsed.currency);
        return;
      }
    }
  }

  private domImages(): void {
    const imgs = Array.from(this.doc.images).slice(0, 120);
    for (const img of imgs) {
      const width = Number.parseInt(img.getAttribute("width") ?? "0", 10);
      const height = Number.parseInt(img.getAttribute("height") ?? "0", 10);
      if ((width > 0 && width < 80) || (height > 0 && height < 80)) continue;
      const candidate =
        img.getAttribute("data-zoom-image") ||
        img.getAttribute("data-large-image") ||
        img.getAttribute("data-original") ||
        img.getAttribute("data-src") ||
        img.currentSrc ||
        img.src;
      if (candidate) this.addImage(candidate, img.alt);
      const srcset = img.getAttribute("srcset");
      if (srcset) {
        const last = srcset.split(",").map((s) => s.trim().split(/\s+/)[0]).filter(Boolean).pop();
        if (last) this.addImage(last, img.alt);
      }
      if (this.product.images.length >= 30) break;
    }
  }

  private attributes(): void {
    for (const row of Array.from(this.doc.querySelectorAll("table tr")).slice(0, 100)) {
      const cells = row.querySelectorAll("td, th");
      if (cells.length < 2) continue;
      const k = textOf(cells[0]);
      const v = textOf(cells[1]);
      if (k && v && k.length <= 60) this.addAttr(k, v);
    }
    for (const dl of Array.from(this.doc.querySelectorAll("dl")).slice(0, 20)) {
      let pending = "";
      for (const child of Array.from(dl.children)) {
        if (child.tagName === "DT") pending = textOf(child);
        else if (child.tagName === "DD" && pending) {
          this.addAttr(pending, textOf(child));
          pending = "";
        }
      }
    }
    for (const li of Array.from(this.doc.querySelectorAll("[class*='spec'] li, [class*='attribute'] li")).slice(0, 60)) {
      const text = textOf(li);
      const idx = text.indexOf(":");
      if (idx > 0) this.addAttr(text.slice(0, idx), text.slice(idx + 1));
    }
  }

  private badges(ratingSel?: string[], reviewSel?: string[], soldSel?: string[]): void {
    const text = normalizeSpace(this.doc.body?.textContent ?? "");
    if (this.product.rating === undefined) {
      const fromSelector = cssText(this.doc, ratingSel);
      const m = (fromSelector || text).match(RATING_RE);
      if (m?.[1]) {
        const n = Number.parseFloat(m[1].replace(",", "."));
        if (Number.isFinite(n) && n > 0 && n <= 5) this.product.rating = n;
      }
    }
    if (this.product.review_count === undefined) {
      const fromSelector = cssText(this.doc, reviewSel);
      const m = (fromSelector || text).match(REVIEW_RE);
      if (m?.[0]) {
        const n = parseCount(m[0]);
        if (n !== undefined) this.product.review_count = n;
      }
    }
    if (this.product.sold_count === undefined) {
      const fromSelector = cssText(this.doc, soldSel);
      const m = (fromSelector || text).match(SOLD_RE);
      if (m?.[0]) {
        const n = parseCount(m[0]);
        if (n !== undefined) this.product.sold_count = n;
      }
    }
  }

  private stockFromText(): void {
    if (this.product.stock_status || this.product.stock !== undefined) return;
    const text = this.doc.body?.textContent ?? "";
    if (ZERO_STOCK.test(text)) {
      this.product.stock_status = "out_of_stock";
      this.product.stock = 0;
    } else if (IN_STOCK.test(text)) {
      this.product.stock_status = "in_stock";
    }
  }

  finish(allowTitleOnly = false): ExtractedProduct {
    const hasSignal =
      allowTitleOnly ||
      this.structured ||
      this.product.price !== undefined ||
      this.product.images.length > 0 ||
      !!this.doc.querySelector("h1");
    if (!hasSignal) {
      throw new Error("No product data found on this page");
    }
    if (this.product.currency) this.product.currency = this.product.currency.toUpperCase();
    if (this.product.price !== undefined && this.adapter.fixPrice) {
      const fixed = this.adapter.fixPrice(this.product.price, this.product.currency ?? "", this.doc);
      if (fixed !== this.product.price) {
        this.product.price = fixed;
        this.warn("price normalized from marketplace micro-units");
      }
    }
    if (!this.product.currency) {
      this.product.currency = inferCurrency(this.pageUrl);
      this.warn(`currency inferred as ${this.product.currency}`);
    }
    if (this.product.price !== undefined) {
      this.product.price = roundPrice(this.product.price, this.product.currency);
    }
    if (this.product.original_price !== undefined) {
      this.product.original_price = roundPrice(this.product.original_price, this.product.currency);
      if (this.product.price !== undefined && this.product.original_price <= this.product.price) {
        delete this.product.original_price;
      }
    }
    if (this.product.rating !== undefined && (this.product.rating < 0 || this.product.rating > 5)) {
      delete this.product.rating;
    }
    this.product.extraction_method = (this.methods[0] as ExtractedProduct["extraction_method"]) ?? "dom";
    if (this.product.images.length === 0) this.warn("no product images found");
    if (this.product.price === undefined) this.warn("price not found");
    if (!this.product.stock_status && this.product.stock === undefined) this.warn("stock status not found");
    if (this.warnings.length > 0) this.product.warnings = this.warnings;
    return this.product;
  }
}

function safeHost(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./, "");
  } catch {
    return "";
  }
}

function inferCurrency(pageUrl: string): string {
  try {
    const host = new URL(pageUrl).hostname.toLowerCase();
    if (host.endsWith(".id")) return "IDR";
    if (host.endsWith(".my")) return "MYR";
    if (host.endsWith(".sg")) return "SGD";
    if (host.endsWith(".ph")) return "PHP";
    if (host.endsWith(".th")) return "THB";
    if (host.endsWith(".vn")) return "VND";
    if (host.endsWith(".co.uk") || host.endsWith(".uk")) return "GBP";
    if (host.endsWith(".jp")) return "JPY";
    if (host.endsWith(".kr")) return "KRW";
    if (host.endsWith(".in")) return "INR";
    if (host.endsWith(".br")) return "BRL";
    if (/\.(de|fr|es|it|nl|at)$/.test(host)) return "EUR";
    return "USD";
  } catch {
    return "IDR";
  }
}

function productScore(node: JsonLdNode): number {
  let score = 0;
  if (jsonString(node, "name")) score += 4;
  if (objects(node, "offers").length > 0) score += 4;
  if (node.image !== undefined) score += 2;
  if (jsonString(node, "description")) score += 1;
  if (jsonString(node, "sku")) score += 1;
  return score;
}

function brandName(node: JsonLdNode): string {
  const brand = node.brand;
  if (typeof brand === "string") return normalizeSpace(brand);
  if (Array.isArray(brand)) {
    const first = brand[0];
    if (typeof first === "string") return normalizeSpace(first);
    if (first && typeof first === "object") return normalizeSpace((first as JsonLdNode).name as string);
    return "";
  }
  if (brand && typeof brand === "object") return normalizeSpace((brand as JsonLdNode).name as string);
  return "";
}

function imagesFromJsonLd(builder: Builder, node: JsonLdNode): void {
  const visit = (value: unknown): void => {
    if (typeof value === "string") builder.addImage(value);
    else if (Array.isArray(value)) value.forEach(visit);
    else if (value && typeof value === "object") {
      const obj = value as JsonLdNode;
      const url = jsonString(obj, "url", "contentUrl", "src");
      if (url) builder.addImage(url);
    }
  };
  visit(node.image);
  visit(node.thumbnailUrl);
}

function microProp(root: Element, name: string): string {
  const el = root.querySelector(`[itemprop='${name}']`);
  if (!el) return "";
  if (el.tagName === "META") return normalizeSpace(el.getAttribute("content"));
  if (el.tagName === "IMG") return normalizeSpace(el.getAttribute("src"));
  if (el.tagName === "LINK" || el.tagName === "A") return normalizeSpace(el.getAttribute("href"));
  if (el.tagName === "TIME") return normalizeSpace(el.getAttribute("datetime"));
  return textOf(el);
}

function breadcrumb(doc: Document): string | undefined {
  for (const selector of ["nav[aria-label*='breadcrumb'] a", "[class*='breadcrumb'] a", "[class*='breadcrumb'] span"]) {
    const nodes = Array.from(doc.querySelectorAll(selector));
    if (nodes.length === 0) continue;
    const parts = nodes.map(textOf).filter((t) => t && t !== ">" && t !== "/");
    if (parts.length > 0) return parts.join(" > ");
  }
  return undefined;
}

export function extractProduct(doc: Document, pageUrl: string, adapter: SiteAdapter, options: BuildOptions = {}): ExtractedProduct {
  const now = options.now ?? new Date();
  if (adapter.key === "shopee" && shopeeChallenge(doc)) {
    throw new ExtractionError("challenge", "Shopee returned a verification challenge. Open the page normally in your browser and try again; Kromeku does not bypass bot checks.");
  }
  const builder = new Builder(doc, pageUrl, adapter, now);
  const shopeeExtra = adapter.key === "shopee" ? extractShopeeProduct(doc, pageUrl) : null;
  if (shopeeExtra?.product.title) builder.setTitle(shopeeExtra.product.title);
  builder.applyJsonLd();
  builder.applyMicrodata();
  builder.applyOpenGraph();
  builder.applyDom();
  let product: ExtractedProduct;
  try {
    product = builder.finish(adapter.key === "shopee" && !!shopeeExtra?.product.title);
  } catch (err) {
    if (adapter.key === "shopee" && shopeeChallenge(doc)) {
      throw new ExtractionError("challenge", "Shopee returned a verification challenge. Open the page normally in your browser and try again; Kromeku does not bypass bot checks.");
    }
    if (err instanceof ExtractionError) throw err;
    throw new ExtractionError("layout_changed", err instanceof Error ? err.message : "No product data found on this page.");
  }
  // Shopify variant JSON is a public storefront island; map it when present.
  if (adapter.key === "shopify" && !product.variants?.length) {
    const variants = shopifyVariants(doc);
    if (variants.length > 0) product.variants = variants;
  }
  if (adapter.key === "shopee") {
    const extra = shopeeExtra ?? extractShopeeProduct(doc, pageUrl);
    const p = extra.product;
    if (!product.title && p.title) product.title = p.title;
    if (!product.description && p.description) product.description = p.description;
    if (product.price === undefined && p.price !== undefined) product.price = p.price;
    if (product.original_price === undefined && p.original_price !== undefined) product.original_price = p.original_price;
    if (!product.currency && p.currency) product.currency = p.currency;
    if (product.stock === undefined && p.stock !== undefined) product.stock = p.stock;
    if (product.sold_count === undefined && p.sold_count !== undefined) product.sold_count = p.sold_count;
    if (product.rating === undefined && p.rating !== undefined) product.rating = p.rating;
    if (product.review_count === undefined && p.review_count !== undefined) product.review_count = p.review_count;
    if (!product.seller_name && p.seller_name) product.seller_name = p.seller_name;
    if (!product.external_id && p.external_id) product.external_id = p.external_id;
    if (product.images.length === 0 && p.images?.length) product.images = p.images;
    if (!product.variants?.length && p.variants?.length) product.variants = p.variants;
    if (p.attributes) product.attributes = { ...p.attributes, ...(product.attributes ?? {}) };
    if (extra.warnings.length > 0) {
      product.warnings = Array.from(new Set([...(product.warnings ?? []), ...extra.warnings]));
    }
  }
  if (!product.title) {
    if (adapter.key === "shopee" && shopeeChallenge(doc)) {
      throw new ExtractionError("challenge", "Shopee returned a verification challenge. Open the page normally in your browser and try again; Kromeku does not bypass bot checks.");
    }
    throw new ExtractionError("layout_changed", "No product title found on this page. The layout may have changed.");
  }
  product.url = pageUrl;
  product.connector = adapter.key;
  return product;
}

function shopifyVariants(doc: Document): ProductVariant[] {
  const out: ProductVariant[] = [];
  for (const script of Array.from(doc.querySelectorAll('script[id^="ProductJson"]'))) {
    try {
      const data = JSON.parse(script.textContent ?? "{}") as {
        variants?: { id?: number | string; title?: string; sku?: string; price?: number | string; compare_at_price?: number | string; available?: boolean; inventory_quantity?: number }[];
      };
      for (const v of data.variants ?? []) {
        const price = typeof v.price === "number" ? v.price : Number.parseFloat(String(v.price ?? ""));
        const original = typeof v.compare_at_price === "number" ? v.compare_at_price : Number.parseFloat(String(v.compare_at_price ?? ""));
        const variant: ProductVariant = {
          external_id: v.id !== undefined ? String(v.id) : undefined,
          sku: v.sku || undefined,
          title: normalizeSpace(v.title),
        };
        if (Number.isFinite(price) && price > 0) variant.price = price;
        if (Number.isFinite(original) && original > 0) variant.original_price = original;
        if (typeof v.inventory_quantity === "number") variant.stock = v.inventory_quantity;
        else variant.stock = v.available ? 1 : 0;
        if (variant.title || variant.sku) out.push(variant);
      }
      if (out.length > 0) break;
    } catch {
      /* ignore malformed variant islands */
    }
  }
  return out;
}

const QUALITY_WEIGHTS: [string, number, (p: ExtractedProduct) => boolean][] = [
  ["title", 15, (p) => p.title.length >= 3],
  ["price", 20, (p) => p.price !== undefined && p.price > 0],
  ["url", 15, (p) => /^https?:/.test(p.url)],
  ["images", 10, (p) => p.images.length > 0],
  ["description", 10, (p) => (p.description?.length ?? 0) >= 30],
  ["currency", 5, (p) => !!p.currency],
  ["sku_or_external_id", 5, (p) => !!p.sku || !!p.external_id],
  ["brand", 5, (p) => !!p.brand],
  ["category", 5, (p) => !!p.category],
  ["stock", 3, (p) => p.stock !== undefined || !!p.stock_status],
  ["rating", 2, (p) => p.rating !== undefined],
  ["seller", 3, (p) => !!p.seller_name],
  ["attributes_or_variants", 2, (p) => Object.keys(p.attributes ?? {}).length > 0 || (p.variants?.length ?? 0) > 0],
];

export function qualityScore(product: ExtractedProduct): number {
  return QUALITY_WEIGHTS.reduce((sum, [, weight, check]) => sum + (check(product) ? weight : 0), 0);
}

export function missingFields(product: ExtractedProduct): string[] {
  return QUALITY_WEIGHTS.filter(([, , check]) => !check(product)).map(([name]) => name);
}
