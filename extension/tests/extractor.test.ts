import { describe, expect, it } from "vitest";
import { adapterByKey, matchAdapter } from "../src/extractor/adapters";
import { detectPage } from "../src/extractor/detect";
import { collectListing } from "../src/extractor/listing";
import { extractProduct, qualityScore } from "../src/extractor/product";
import {
  DOM_PRODUCT_HTML,
  JSONLD_PRODUCT_HTML,
  LISTING_HTML,
  SHOPEE_HTML,
  SHOPIFY_HTML,
  UNSUPPORTED_HTML,
} from "./fixtures";

function doc(html: string): Document {
  return new DOMParser().parseFromString(html, "text/html");
}

function pageUrl(path: string): string {
  return `https://shop.example.com${path}`;
}

describe("extractProduct", () => {
  it("extracts JSON-LD product data with quality", () => {
    const url = pageUrl("/product/fixture");
    const product = extractProduct(doc(JSONLD_PRODUCT_HTML), url, adapterByKey("generic"));
    expect(product.title).toBe("Fixture Product");
    expect(product.price).toBe(149000);
    expect(product.currency).toBe("IDR");
    expect(product.brand).toBe("Fixture Brand");
    expect(product.seller_name).toBe("Fixture Seller");
    expect(product.sku).toBe("FIX-001");
    expect(product.rating).toBe(4.7);
    expect(product.review_count).toBe(128);
    expect(product.images.length).toBeGreaterThanOrEqual(2);
    expect(product.extraction_method).toBe("jsonld");
    expect(product.url).toBe(url);
    expect(qualityScore(product)).toBeGreaterThanOrEqual(70);
  });

  it("falls back to DOM heuristics and parses Indonesian badges", () => {
    const product = extractProduct(doc(DOM_PRODUCT_HTML), pageUrl("/product/dom"), adapterByKey("generic"));
    expect(product.title).toBe("DOM Product");
    expect(product.price).toBe(149000);
    expect(product.original_price).toBe(199000);
    expect(product.rating).toBe(4.8);
    expect(product.review_count).toBe(210);
    expect(product.sold_count).toBe(1200);
    expect(product.attributes?.Material).toBe("Cotton");
    expect(product.images.every((i) => !i.url.includes("icon"))).toBe(true);
  });

  it("normalizes Shopee micro-unit prices only with visible confirmation", () => {
    const product = extractProduct(doc(SHOPEE_HTML), "https://shopee.co.id/product/1/2", adapterByKey("shopee"));
    expect(product.price).toBe(150000);
    expect(product.currency).toBe("IDR");
  });

  it("extracts Shopify variants", () => {
    const product = extractProduct(doc(SHOPIFY_HTML), "https://shop.example.com/products/tee", adapterByKey("shopify"));
    expect(product.title).toBe("Shopify Tee");
    expect(product.variants?.length).toBe(2);
    expect(product.variants?.[0]?.sku).toBe("TEE-S");
    expect(product.variants?.[1]?.stock).toBe(0);
  });

  it("throws a clear error when no product data exists", () => {
    expect(() => extractProduct(doc(UNSUPPORTED_HTML), pageUrl("/blog/post"), adapterByKey("generic"))).toThrow(
      /product data/i,
    );
  });
});

describe("detectPage", () => {
  it("detects a product page", () => {
    const url = pageUrl("/product/fixture");
    const detection = detectPage(doc(JSONLD_PRODUCT_HTML), url);
    expect(detection.kind).toBe("product");
    expect(detection.hasProductData).toBe(true);
    expect(detection.confidence).toBeGreaterThan(0.9);
  });

  it("detects a listing with pagination", () => {
    const detection = detectPage(doc(LISTING_HTML), pageUrl("/category/catalog"));
    expect(detection.kind).toBe("category");
    expect(detection.productLinks).toBe(6);
    expect(detection.pagination).toBe(true);
  });

  it("detects unsupported pages", () => {
    const detection = detectPage(doc(UNSUPPORTED_HTML), pageUrl("/blog/post"));
    expect(detection.kind).toBe("unsupported");
  });

  it("selects content-based adapters", () => {
    const docShopify = doc(SHOPIFY_HTML);
    const adapter = matchAdapter(new URL("https://shop.example.com/products/tee"), docShopify);
    expect(adapter.key).toBe("shopify");
  });
});

describe("collectListing", () => {
  it("collects product cards with prices and de-duplicates", () => {
    const items = collectListing(doc(LISTING_HTML), pageUrl("/category/catalog"), adapterByKey("generic"));
    expect(items.length).toBe(6);
    expect(items[0]?.title).toBe("Product 1");
    expect(items[0]?.price).toBe(25000);
    expect(new Set(items.map((i) => i.url)).size).toBe(6);
  });

  it("respects the item limit", () => {
    const items = collectListing(doc(LISTING_HTML), pageUrl("/category/catalog"), adapterByKey("generic"), 3);
    expect(items.length).toBe(3);
  });
});
