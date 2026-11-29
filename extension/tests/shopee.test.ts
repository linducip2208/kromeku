import { describe, expect, it } from "vitest";
import { adapterByKey } from "../src/extractor/adapters";
import { extractProduct } from "../src/extractor/product";
import { shopeeIds } from "../src/extractor/shopee";
import { collectListing } from "../src/extractor/listing";
import { detectPage } from "../src/extractor/detect";
import { ExtractionError } from "../src/lib/errors";

function doc(html: string): Document {
  return new DOMParser().parseFromString(html, "text/html");
}

const SHOPEE_STATE = `<html><body>
  <div>Rp 150.000</div>
  <script id="__NEXT_DATA__" type="application/json">
  {"props":{"pageProps":{"item":{
    "itemid":123456,"shopid":98765,"name":"Kaos Premium","description":"Bahan cotton combed",
    "price":150000,"price_before_discount":200000,"stock":5,"historical_sold":321,
    "shop_name":"Toko Contoh","item_rating":{"rating_star":4.8,"rating_count":[57,3,1,0,0,2]},
    "images":["https://cf.shopee.co.id/file/abc","https://cf.shopee.co.id/file/def"],
    "tier_variations":[{"name":"Warna","options":["Hitam","Putih"]},{"name":"Ukuran","options":["M","L"]}],
    "models":[
      {"name":"Hitam, M","modelid":11,"price":150000,"stock":2},
      {"name":"Putih, L","modelid":12,"price":160000,"price_before_discount":180000,"stock":3}
    ]
  }}}}
  </script>
</body></html>`;

const SHOPEE_MICRO = `<html><body>
  <div>Rp 150.000</div>
  <script id="__NEXT_DATA__" type="application/json">
  {"data":{"item":{"item_id":99,"name":"Micro Item","price":15000000000}}}
  </script>
</body></html>`;

const SHOPEE_CHALLENGE = `<html><body><h1>Verify you are human</h1><p>Please complete the verification</p></body></html>`;

describe("Shopee URL ids", () => {
  it("reads shop and item ids from both URL shapes", () => {
    expect(shopeeIds("https://shopee.co.id/Kaos-Premium-i.98765.123456")).toEqual({ shopId: "98765", itemId: "123456" });
    expect(shopeeIds("https://shopee.co.id/product/98765/123456")).toEqual({ shopId: "98765", itemId: "123456" });
    expect(shopeeIds("https://shopee.co.id/search?keyword=kaos")).toEqual({});
  });
});

describe("Shopee embedded state", () => {  it("extracts product fields and variants", () => {
    const product = extractProduct(
      doc(SHOPEE_STATE),
      "https://shopee.co.id/Kaos-Premium-i.98765.123456",
      adapterByKey("shopee"),
    );
    expect(product.external_id).toBe("123456");
    expect(product.title).toBe("Kaos Premium");
    expect(product.description).toBe("Bahan cotton combed");
    expect(product.price).toBe(150000);
    expect(product.original_price).toBe(200000);
    expect(product.currency).toBe("IDR");
    expect(product.stock).toBe(5);
    expect(product.sold_count).toBe(321);
    expect(product.rating).toBe(4.8);
    expect(product.review_count).toBe(57);
    expect(product.seller_name).toBe("Toko Contoh");
    expect(product.images.length).toBe(2);
    expect(product.variants?.length).toBe(2);
    expect(product.variants?.[0]?.attributes).toEqual({ Warna: "Hitam", Ukuran: "M" });
    expect(product.variants?.[1]?.price).toBe(160000);
    expect(product.variants?.[1]?.stock).toBe(3);
    expect(product.attributes?.["Shopee shop id"]).toBe("98765");
  });

  it("normalizes micro-unit prices only when a visible price confirms it", () => {
    const product = extractProduct(
      doc(SHOPEE_MICRO),
      "https://shopee.co.id/product/1/99",
      adapterByKey("shopee"),
    );
    expect(product.price).toBe(150000);
    expect(product.external_id).toBe("99");
  });

  it("surfaces a challenge instead of guessing", () => {
    let caught: unknown;
    try {
      extractProduct(doc(SHOPEE_CHALLENGE), "https://shopee.co.id/product/1/2", adapterByKey("shopee"));
    } catch (err) {
      caught = err;
    }
    expect(caught).toBeInstanceOf(ExtractionError);
    expect((caught as ExtractionError).code).toBe("challenge");
  });
});

describe("Shopee listing and detection", () => {
  it("detects -i. product URLs", () => {
    const detection = detectPage(doc("<html><body><h1>Kaos</h1><div class=\"price\">Rp 150.000</div></body></html>"), "https://shopee.co.id/Kaos-Premium-i.98765.123456");
    expect(detection.kind).toBe("product");
    expect(detection.adapter).toBe("shopee");
  });

  it("collects listing cards linked with -i. URLs", () => {
    const html = `<html><body>
      <div class="product-card"><a href="/Kaos-Hitam-i.1.111"><h3>Kaos Hitam</h3></a><span>Rp 150.000</span><img src="https://cf.shopee.co.id/file/a"></div>
      <div class="product-card"><a href="/Kaos-Putih-i.1.112"><h3>Kaos Putih</h3></a><span>Rp 160.000</span></div>
      <a href="/Kaos-Hitam-i.1.111"><h3>Kaos Hitam duplicate</h3></a>
    </body></html>`;
    const items = collectListing(doc(html), "https://shopee.co.id/shop/1", adapterByKey("shopee"));
    expect(items.length).toBe(2);
    expect(items.map((item) => item.external_id)).toContain("111");
    expect(items.every((item) => item.price && item.price > 0)).toBe(true);
  });
});
