/** Small DOM helpers shared by adapters and the extractor. */
import { parsePrice } from "./money";

export function normalizeSpace(value: string | null | undefined): string {
  return (value ?? "").replace(/\u00a0/g, " ").replace(/\u200b/g, "").replace(/\s+/g, " ").trim();
}

export function textOf(el: Element | null | undefined): string {
  if (!el) return "";
  const clone = el.cloneNode(true) as Element;
  clone.querySelectorAll("script, style, template, noscript").forEach((n) => n.remove());
  return normalizeSpace(clone.textContent ?? "");
}

export function metaAll(doc: Document, keys: string[]): string[] {
  const wanted = new Set(keys.map((k) => k.toLowerCase()));
  const out: string[] = [];
  doc.querySelectorAll("meta").forEach((meta) => {
    const key = (
      meta.getAttribute("property") ??
      meta.getAttribute("name") ??
      meta.getAttribute("itemprop") ??
      ""
    ).toLowerCase();
    const content = normalizeSpace(meta.getAttribute("content"));
    if (wanted.has(key) && content) out.push(content);
  });
  return out;
}

export function meta(doc: Document, keys: string[]): string {
  return metaAll(doc, keys)[0] ?? "";
}

export function absoluteUrl(ref: string | null | undefined, base: string): string {
  const value = normalizeSpace(ref);
  if (!value) return "";
  if (/^(data|javascript|blob|about):/i.test(value)) return "";
  try {
    return new URL(value, base).toString();
  } catch {
    return "";
  }
}

/** Strips tracking params and normalizes a product URL. */
export function canonicalUrl(raw: string, base: string): string {
  try {
    const u = new URL(raw, base);
    u.hash = "";
    const drop = /^(utm_|spm|scm|fbclid|gclid|msclkid|igshid|share|ref$|referrer|source$|campaign$|affiliate|aff_id|tracking|si$|is_from_login|smtt)/i;
    const keep: [string, string][] = [];
    u.searchParams.forEach((value, key) => {
      if (!drop.test(key)) keep.push([key, value]);
    });
    keep.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
    const query = new URLSearchParams(keep).toString();
    let path = u.pathname.replace(/\/+$/, "");
    if (!path) path = "/";
    return `${u.protocol}//${u.host.toLowerCase()}${path}${query ? `?${query}` : ""}`;
  } catch {
    return raw;
  }
}

export function slugify(value: string): string {
  return (
    value
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .slice(0, 200) || "product"
  );
}

export function firstMatch(text: string, regex: RegExp): string {
  const m = text.match(regex);
  return m?.[1] ?? "";
}

export function parseCount(raw: string): number | undefined {
  const s = raw.toLowerCase().trim();
  let mult = 1;
  if (/rb|k/.test(s)) mult = 1_000;
  if (/jt|m/.test(s) && !/k/.test(s)) mult = 1_000_000;
  let cleaned = s.replace(/[^\d.,]/g, "");
  if (!cleaned) return undefined;
  if (mult > 1) {
    cleaned = cleaned.replace(/,/g, ".");
    if ((cleaned.match(/\./g) ?? []).length > 1) cleaned = cleaned.replace(/\./g, "");
  } else {
    cleaned = cleaned.replace(/[.,]/g, "");
  }
  const n = Number.parseFloat(cleaned);
  if (!Number.isFinite(n) || n < 0) return undefined;
  return Math.round(n * mult);
}

export function stripHtml(value: string): string {
  if (!value) return "";
  if (typeof DOMParser !== "undefined") {
    const parsed = new DOMParser().parseFromString(value, "text/html");
    return textOf(parsed.body);
  }
  if (typeof document !== "undefined") {
    const div = document.createElement("div");
    div.innerHTML = value;
    return textOf(div);
  }
  return normalizeSpace(value.replace(/<[^>]+>/g, " "));
}

export interface JsonLdNode {
  [key: string]: unknown;
}

export function jsonLdNodes(doc: Document): JsonLdNode[] {
  const nodes: JsonLdNode[] = [];
  doc.querySelectorAll('script[type="application/ld+json"]').forEach((script) => {
    const raw = (script.textContent ?? "").trim().replace(/^<!--|-->$/g, "");
    if (!raw) return;
    try {
      const parsed: unknown = JSON.parse(raw);
      collect(parsed, nodes, 0);
    } catch {
      /* malformed structured data is ignored */
    }
  });
  return nodes;
}

function collect(value: unknown, out: JsonLdNode[], depth: number): void {
  if (depth > 20 || value === null) return;
  if (Array.isArray(value)) {
    value.forEach((v) => collect(v, out, depth + 1));
    return;
  }
  if (typeof value === "object") {
    const obj = value as JsonLdNode;
    out.push(obj);
    Object.values(obj).forEach((v) => collect(v, out, depth + 1));
  }
}

export function isType(node: JsonLdNode, type: string): boolean {
  const t = node["@type"];
  const list = Array.isArray(t) ? t : [t];
  return list.some((x) => typeof x === "string" && x.toLowerCase().endsWith(type.toLowerCase()));
}

export function jsonString(node: JsonLdNode | null | undefined, ...keys: string[]): string {
  if (!node) return "";
  for (const key of keys) {
    const v = node[key];
    if (typeof v === "string" && v.trim()) return normalizeSpace(v);
    if (typeof v === "number") return String(v);
    if (v && typeof v === "object" && !Array.isArray(v)) {
      const nested = v as JsonLdNode;
      if (typeof nested.name === "string") return normalizeSpace(nested.name);
      if (typeof nested.url === "string") return normalizeSpace(nested.url);
    }
  }
  return "";
}

export function jsonNumber(node: JsonLdNode | null | undefined, ...keys: string[]): number | undefined {
  if (!node) return undefined;
  for (const key of keys) {
    const v = node[key];
    if (typeof v === "number" && Number.isFinite(v)) return v;
    if (typeof v === "string") {
      const parsed = parsePrice(v);
      if (parsed.ok) return parsed.amount;
    }
  }
  return undefined;
}

export function firstObject(node: JsonLdNode, key: string): JsonLdNode | undefined {
  const v = node[key];
  if (Array.isArray(v)) return v.find((x) => x && typeof x === "object") as JsonLdNode | undefined;
  if (v && typeof v === "object") return v as JsonLdNode;
  return undefined;
}

export function objects(node: JsonLdNode, key: string): JsonLdNode[] {
  const v = node[key];
  if (Array.isArray(v)) return v.filter((x) => x && typeof x === "object") as JsonLdNode[];
  if (v && typeof v === "object") return [v as JsonLdNode];
  return [];
}

export function cssText(doc: Document, selectors: string[] | undefined): string {
  if (!selectors) return "";
  for (const sel of selectors) {
    try {
      const el = doc.querySelector(sel);
      const t = textOf(el);
      if (t) return t;
    } catch {
      /* ignore invalid selectors from user configuration */
    }
  }
  return "";
}

export function cssAttr(doc: Document, selectors: string[] | undefined, attr: string): string {
  if (!selectors) return "";
  for (const sel of selectors) {
    try {
      const el = doc.querySelector(sel);
      const v = el?.getAttribute(attr);
      if (v) return v;
    } catch {
      /* ignore */
    }
  }
  return "";
}
