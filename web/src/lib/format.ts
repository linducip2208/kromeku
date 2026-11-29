const dateFmt = new Intl.DateTimeFormat("en-GB", { day: "2-digit", month: "short", year: "numeric" });
const dateTimeFmt = new Intl.DateTimeFormat("en-GB", {
  day: "2-digit",
  month: "short",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});

export function fmtMoney(value: number | undefined | null, currency = "IDR"): string {
  if (value === undefined || value === null || Number.isNaN(value)) return "—";
  const zeroDecimal = ["IDR", "VND", "KRW", "JPY", "CLP"].includes(currency.toUpperCase());
  return new Intl.NumberFormat(currency === "IDR" ? "id-ID" : "en-US", {
    style: "currency",
    currency: currency || "IDR",
    maximumFractionDigits: zeroDecimal ? 0 : 2,
    minimumFractionDigits: 0,
  }).format(value);
}

export function fmtCompact(value: number | undefined | null): string {
  if (value === undefined || value === null) return "—";
  return new Intl.NumberFormat("en-US", { notation: "compact", maximumFractionDigits: 1 }).format(value);
}

export function fmtNumber(value: number | undefined | null): string {
  if (value === undefined || value === null) return "—";
  return new Intl.NumberFormat("en-US").format(value);
}

export function fmtDate(value?: string | null): string {
  if (!value) return "—";
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? "—" : dateFmt.format(d);
}

export function fmtDateTime(value?: string | null): string {
  if (!value) return "—";
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? "—" : dateTimeFmt.format(d);
}

export function timeAgo(value?: string | null): string {
  if (!value) return "—";
  const d = new Date(value).getTime();
  if (Number.isNaN(d)) return "—";
  const seconds = Math.round((Date.now() - d) / 1000);
  if (seconds < 60) return "just now";
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.round(hours / 24);
  if (days < 30) return `${days}d ago`;
  return fmtDate(value ?? undefined);
}

export function fmtBytes(bytes: number | undefined | null): string {
  if (!bytes) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}

export type Tone = "neutral" | "success" | "warning" | "danger" | "info" | "accent";

export function statusTone(status: string | undefined): Tone {
  switch ((status ?? "").toLowerCase()) {
    case "active":
    case "paid":
    case "completed":
    case "succeeded":
    case "sent":
    case "received":
    case "connected":
    case "in_stock":
      return "success";
    case "pending":
    case "queued":
    case "open":
    case "processing":
    case "shipped":
    case "partial":
    case "trialing":
    case "draft":
    case "preorder":
      return "info";
    case "past_due":
    case "paused":
    case "warning":
    case "low":
    case "backorder":
      return "warning";
    case "failed":
    case "dead":
    case "canceled":
    case "suspended":
    case "error":
    case "expired":
    case "out_of_stock":
    case "refunded":
    case "disabled":
      return "danger";
    case "running":
    case "sending":
      return "accent";
    default:
      return "neutral";
  }
}

export function qualityTone(score: number): Tone {
  if (score >= 80) return "success";
  if (score >= 60) return "info";
  if (score >= 40) return "warning";
  return "danger";
}

export function percent(value: number, total: number): number {
  if (total <= 0) return 0;
  return Math.min(100, Math.round((value / total) * 100));
}

export function titleCase(value: string): string {
  return value
    .replace(/[_-]+/g, " ")
    .replace(/\b\w/g, (c) => c.toUpperCase());
}
