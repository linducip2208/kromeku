import type { CustomRules } from "../types";
import { normalizeSpace } from "../lib/dom";
import { parsePrice } from "../lib/money";

export type SelectorField =
  | "title"
  | "price"
  | "originalPrice"
  | "description"
  | "images"
  | "brand"
  | "category"
  | "seller"
  | "sku"
  | "stock"
  | "rating"
  | "reviewCount"
  | "soldCount"
  | "attributes"
  | "externalId"
  | "productLink";

export interface SiteAdapter {
  key: string;
  name: string;
  priority: number;
  hosts: RegExp[];
  detect?: (doc: Document) => boolean;
  selectors?: Partial<Record<SelectorField, string[]>>;
  productPath?: RegExp;
  fixPrice?: (price: number, currency: string, doc: Document) => number;
  version: string;
  notes?: string;
}

const SHOPIFY_MARKERS = ["cdn.shopify.com", "Shopify.theme", "ShopifyAnalytics", "ProductJson", "shopify-section"];

export const ADAPTERS: SiteAdapter[] = [
  {
    key: "shopee",
    name: "Shopee",
    priority: 90,
    version: "1.0.0",
    hosts: [/(^|\.)shopee\.(co\.id|com\.my|sg|ph|co\.th|vn|tw|com\.br|com\.mx|com)$/i],
    productPath: /\/(product|item)\/|-i\./i,
    selectors: {
      title: ["h1", "[class*='product-name']", "[data-testid*='product-name']"],
      price: ["[class*='price']", "[data-testid*='price']"],
      originalPrice: ["[class*='original-price']", "del", "s"],
      description: ["[class*='product-detail']", "#product-detail", "[class*='description']"],
      images: ["[class*='product-image'] img", "[class*='gallery'] img"],
      seller: ["[class*='shop-name']", "[class*='seller']"],
      rating: ["[class*='rating']"],
      soldCount: ["[class*='sold']"],
      productLink: ["a[href*='/product/']", "a[href*='-i.']"],
    },
    fixPrice: (price, currency, doc) => {
      // Some Shopee surfaces expose prices in 1/100000 units. Only rescale when
      // a visible formatted price confirms the conversion.
      if (currency !== "IDR" || price < 1_000_000) return price;
      const scaled = price / 100_000;
      const text = normalizeSpace(doc.body?.textContent ?? "");
      const matches = text.match(/Rp\s?([0-9][0-9.]{2,})/g) ?? [];
      for (const m of matches.slice(0, 50)) {
        const parsed = parsePrice(m);
        if (!parsed.ok || parsed.amount <= 0) continue;
        if (Math.abs(parsed.amount - scaled) / Math.max(parsed.amount, 1) < 0.01) return scaled;
      }
      return price;
    },
    notes: "Public product pages only. Bot challenges are surfaced, never bypassed.",
  },
  {
    key: "tokopedia",
    name: "Tokopedia",
    priority: 90,
    version: "1.0.0",
    hosts: [/(^|\.)tokopedia\.com$/i],
    productPath: /\/[^/]+\/[^/]+/i,
    selectors: {
      title: ["h1[data-testid*='ProductName']", "h1[data-testid*='product']", "h1"],
      price: ["[data-testid*='ProductPrice']", "[data-testid*='price']", "[class*='price']"],
      originalPrice: ["[data-testid*='OriginalPrice']", "del", "s"],
      description: ["[data-testid*='Description']", "[class*='description']", "#description"],
      images: ["[data-testid*='image'] img", "[class*='image'] img"],
      seller: ["[data-testid*='ShopName']", "[data-testid*='store']", "[class*='shop-name']"],
      category: ["[data-testid*='Breadcrumb'] a", "[class*='breadcrumb'] a"],
      rating: ["[data-testid*='Rating']"],
      soldCount: ["[data-testid*='Sold']"],
      productLink: ["a[href*='tokopedia.com/']"],
    },
    notes: "Public product pages only.",
  },
  {
    key: "shopify",
    name: "Shopify",
    priority: 70,
    version: "1.0.0",
    hosts: [/myshopify\.com$/i],
    productPath: /\/products\//i,
    detect: (doc) => SHOPIFY_MARKERS.some((m) => (doc.documentElement?.innerHTML ?? "").includes(m)),
    selectors: {
      title: ["h1.product__title", "h1[class*='product']", "h1"],
      price: ["[data-product-price]", ".price__regular .price-item", ".price .price-item--regular"],
      originalPrice: [".price__sale s", "s.price-item--regular", "[class*='compare-at']"],
      description: [".product__description", "[class*='product-description']", "#ProductDescription"],
      images: [".product__media img", "[class*='product-gallery'] img"],
      sku: ["[data-product-sku]", ".product-sku", "variant-sku"],
    },
  },
  {
    key: "woocommerce",
    name: "WooCommerce",
    priority: 60,
    version: "1.0.0",
    hosts: [],
    productPath: /\/product\//i,
    detect: (doc) => {
      const html = (doc.documentElement?.innerHTML ?? "").toLowerCase();
      return (
        html.includes("woocommerce-page") ||
        html.includes('class="product type-product') ||
        html.includes("wp-content/plugins/woocommerce") ||
        (doc.querySelector('meta[name="generator"]')?.getAttribute("content") ?? "").toLowerCase().includes("woocommerce")
      );
    },
    selectors: {
      title: ["h1.product_title", ".product_title", "h1"],
      price: [".summary .price ins .woocommerce-Price-amount", ".woocommerce-Price-amount", "[itemprop='price']"],
      originalPrice: [".summary .price del .woocommerce-Price-amount", "del .woocommerce-Price-amount"],
      description: ["#tab-description", ".woocommerce-Tabs-panel--description", ".woocommerce-product-details__short-description"],
      images: [".woocommerce-product-gallery img", ".product-images img"],
      sku: [".sku"],
      category: [".posted_in a", ".product_meta .posted_in"],
      stock: [".stock"],
    },
  },
  {
    key: "wordpress",
    name: "WordPress",
    priority: 20,
    version: "1.0.0",
    hosts: [],
    productPath: /\/(product|produk|shop)\//i,
    detect: (doc) => {
      const generator = (doc.querySelector('meta[name="generator"]')?.getAttribute("content") ?? "").toLowerCase();
      return generator.includes("wordpress") || (doc.documentElement?.innerHTML ?? "").includes("/wp-content/");
    },
    selectors: {
      title: ["h1.entry-title", "h1.product_title", "h1"],
      price: ["[itemprop='price']", ".price", ".harga"],
      description: [".entry-content", ".woocommerce-product-details__short-description"],
      images: [".entry-content img", ".woocommerce-product-gallery img", "img.wp-post-image"],
      category: [".cat-links a", ".posted_in a"],
    },
  },
  {
    key: "generic",
    name: "Generic Website",
    priority: 0,
    version: "1.0.0",
    hosts: [],
    productPath: /\/(product|produk|item|p|dp)\//i,
    selectors: {},
  },
];

export function adapterByKey(key: string): SiteAdapter {
  return ADAPTERS.find((a) => a.key === key) ?? ADAPTERS[ADAPTERS.length - 1]!;
}

export function customAdapter(rules: CustomRules): SiteAdapter {
  return {
    key: "custom",
    name: "Custom rules",
    priority: 1000,
    version: "1.0.0",
    hosts: rules.hosts.map((h) => new RegExp(`^${escapeRegExp(h).replace(/\\\*/g, ".*")}$`, "i")),
    productPath: /.*/,
    selectors: {
      title: rules.selectors.title,
      price: rules.selectors.price,
      originalPrice: rules.selectors.originalPrice,
      description: rules.selectors.description,
      images: rules.selectors.images,
      brand: rules.selectors.brand,
      category: rules.selectors.category,
      seller: rules.selectors.seller,
      sku: rules.selectors.sku,
      stock: rules.selectors.stock,
      rating: rules.selectors.rating,
      reviewCount: rules.selectors.reviewCount,
      soldCount: rules.selectors.soldCount,
      productLink: rules.selectors.productLink,
    },
  };
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export function matchAdapter(url: URL, doc: Document, customRules: CustomRules[] = []): SiteAdapter {
  for (const rules of customRules) {
    const adapter = customAdapter(rules);
    if (adapter.hosts.some((h) => h.test(url.hostname))) {
      return adapter;
    }
  }
  const hostMatches = ADAPTERS.filter((a) => a.hosts.some((h) => h.test(url.hostname))).sort(
    (a, b) => b.priority - a.priority,
  );
  if (hostMatches.length > 0) return hostMatches[0]!;
  const detected = ADAPTERS.filter((a) => a.detect?.(doc)).sort((a, b) => b.priority - a.priority);
  if (detected.length > 0) return detected[0]!;
  return adapterByKey("generic");
}

/** Hosts where we intentionally do not offer extraction. */
export const BLOCKED_HOSTS = [
  /(^|\.)chrome\.google\.com$/i,
  /(^|\.)chrome\.webstore\.com$/i,
  /(^|\.)chromewebstore\.google\.com$/i,
];

export function isBlockedPage(url: URL): boolean {
  if (!/^https?:$/.test(url.protocol)) return true;
  return BLOCKED_HOSTS.some((r) => r.test(url.hostname));
}
