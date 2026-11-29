export async function sha256Hex(input: string): Promise<string> {
  const bytes = new TextEncoder().encode(input);
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

/** Stable canonical product URL for de-duplication (mirrors the backend). */
export function dedupeKey(url: string): string {
  try {
    const u = new URL(url);
    u.hash = "";
    const drop = /^(utm_|spm|scm|fbclid|gclid|msclkid|igshid|share|ref$|referrer|source$|campaign$|affiliate|aff_id|tracking|si$)/i;
    const pairs: [string, string][] = [];
    u.searchParams.forEach((v, k) => {
      if (!drop.test(k)) pairs.push([k, v]);
    });
    pairs.sort((a, b) => (a[0] < b[0] ? -1 : 1));
    const q = new URLSearchParams(pairs).toString();
    const path = u.pathname.replace(/\/+$/, "") || "/";
    return `${u.protocol}//${u.host.toLowerCase()}${path}${q ? `?${q}` : ""}`;
  } catch {
    return url.trim();
  }
}
