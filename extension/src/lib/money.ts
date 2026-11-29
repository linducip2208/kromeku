const ZERO_DECIMAL = new Set([
  "IDR", "VND", "KRW", "JPY", "CLP", "ISK", "PYG", "UGX", "RWF", "XAF", "XOF", "XPF", "KMF", "GNF", "MGA",
]);

const SYMBOLS: Record<string, string> = {
  Rp: "IDR", IDR: "IDR", "US$": "USD", $: "USD", USD: "USD", "€": "EUR", EUR: "EUR",
  "£": "GBP", GBP: "GBP", "S$": "SGD", SGD: "SGD", RM: "MYR", MYR: "MYR", "฿": "THB", THB: "THB",
  "₱": "PHP", PHP: "PHP", "₫": "VND", VND: "VND", "¥": "JPY", JPY: "JPY", CNY: "CNY",
  "₹": "INR", INR: "INR", "₩": "KRW", KRW: "KRW", "R$": "BRL", BRL: "BRL", "₺": "TRY", TRY: "TRY",
  AED: "AED", SAR: "SAR", "A$": "AUD", AUD: "AUD", "C$": "CAD", CAD: "CAD", CHF: "CHF", HKD: "HKD",
};

export interface ParsedPrice {
  amount: number;
  currency: string;
  ok: boolean;
}

export function detectCurrency(input: string): string {
  const iso = input.match(/\b([A-Z]{3})\b/);
  if (iso && (SYMBOLS[iso[1]!] || ZERO_DECIMAL.has(iso[1]!))) return iso[1]!;
  let best = { symbol: "", index: Number.MAX_SAFE_INTEGER };
  for (const symbol of Object.keys(SYMBOLS)) {
    const idx = input.indexOf(symbol);
    if (idx >= 0 && (idx < best.index || (idx === best.index && symbol.length > best.symbol.length))) {
      best = { symbol, index: idx };
    }
  }
  return best.symbol ? SYMBOLS[best.symbol]! : "";
}

export function parsePrice(input: string | null | undefined): ParsedPrice {
  const raw = (input ?? "").replace(/\u00a0|\u202f/g, " ").trim();
  if (!raw) return { amount: 0, currency: "", ok: false };
  const currency = detectCurrency(raw);
  const match = raw.match(/[0-9][0-9.,\s']*/);
  if (!match) return { amount: 0, currency, ok: false };
  const num = match[0]!.trim();
  const lastDot = num.lastIndexOf(".");
  const lastComma = num.lastIndexOf(",");
  let normalized = num;
  if (lastDot >= 0 && lastComma >= 0) {
    const decimalIndex = Math.max(lastDot, lastComma);
    const intPart = num.slice(0, decimalIndex).replace(/[.,]/g, "");
    const fracPart = num.slice(decimalIndex + 1);
    normalized = `${intPart}.${fracPart}`;
  } else if (lastDot >= 0 || lastComma >= 0) {
    const sep = lastDot >= 0 ? "." : ",";
    const parts = num.split(sep);
    const count = parts.length - 1;
    const after = parts[parts.length - 1] ?? "";
    const isThousands = count > 1 || (after.length === 3 && (parts[0]?.length ?? 0) <= 3) || after.length > 3;
    if (isThousands) normalized = num.split(sep).join("");
    else {
      const idx = num.lastIndexOf(sep);
      normalized = `${num.slice(0, idx).replace(/[.,]/g, "")}.${num.slice(idx + 1)}`;
    }
  }
  const amount = Number.parseFloat(normalized.replace(/[^\d.]/g, ""));
  if (!Number.isFinite(amount) || amount < 0) return { amount: 0, currency, ok: false };
  return { amount, currency, ok: true };
}

export function roundPrice(value: number, currency: string): number {
  if (ZERO_DECIMAL.has(currency.toUpperCase())) return Math.round(value);
  return Math.round(value * 100) / 100;
}

export function formatMoney(value: number | undefined, currency: string): string {
  if (value === undefined) return "—";
  if (ZERO_DECIMAL.has(currency.toUpperCase())) return value.toLocaleString("id-ID");
  return value.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

export function isZeroDecimal(currency: string): boolean {
  return ZERO_DECIMAL.has(currency.toUpperCase());
}
