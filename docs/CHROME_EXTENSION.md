# Chrome Extension

Manifest V3, TypeScript, no remote code, no bundled secrets.

## 1. Architecture

```
popup (UI)  ──runtime messages──►  service worker  ──HTTPS──►  Go API
                                      │
                                      ├── chrome.storage.local (token, queue, history)
                                      └── alarms (resume interrupted queue)

content script (DOM)  ──runtime messages──►  popup
   extractor/ (pure functions: DOM, JSON-LD, OG, microdata, embedded)
   adapters  (Shopee, Tokopedia, Shopify, WooCommerce, WordPress, generic, custom)
```

The service worker has no DOM, so parsing always happens in the content script. The content script never holds credentials; only the worker talks to the API.

## 2. Permissions

| Permission | Why |
|---|---|
| `storage` | Token, pending queue, dedupe hashes, history |
| `alarms` | Resume interrupted batches after MV3 worker suspension |
| `activeTab` | Identify the current tab when the popup opens |
| `scripting` | Inject the content script into a tab that predates installation |
| `host_permissions: http/https` | Universal extraction: the user may point the extension at any store |

No `cookies`, `webRequest`, `tabs` history, clipboard or download permissions are requested. If you only support known marketplaces, narrow `host_permissions` and `content_scripts.matches` in `manifest.json`.

CSP is declared as `script-src 'self'; object-src 'self'`; there is no remote code and no inline script.

## 3. Authentication

1. The user opens Options (or popup login) and enters the API base URL, email and password.
2. `POST /api/v1/extension/sessions` verifies credentials and returns a scoped `usext_…` token.
3. The token is stored in `chrome.storage.local`; the password is discarded.
4. Scopes are derived from the user's role (server-side) and capped to extension permissions. A viewer receives read-only scopes and cannot submit.
5. Tokens expire (default 90 days) and are revocable per device from the dashboard (**Chrome extension → sessions**) or the extension's Options page.
6. `POST /api/v1/extension/logout` revokes the current token.

The extension never contains an API secret. URLs with embedded credentials are rejected by the backend.

## 4. Page detection

`src/extractor/detect.ts` reports:

- `product` — JSON-LD Product or a visible price plus a product heading/path.
- `listing` — multiple product links without a product detail signal.
- `search` — search query parameter plus product links.
- `store` — `/shop|store|seller|toko|merchant/` plus cards.
- `category` — category path or breadcrumb plus cards.
- `unsupported` — browser pages, web store, or no product signals.

It also reports adapter confidence, product-link count, pagination, infinite-scroll signals and lazy-image count.

## 5. Extraction

Priority: custom selector rules → JSON-LD → microdata → embedded JSON → Open Graph → DOM heuristics.

Fields: title, description, URL, external ID, SKU, price, original price, discount, currency, stock, stock status, images, variants, attributes, category, brand, seller, rating, review count, sold count, shipping info, connector, method, timestamp, warnings.

Shopee micro-unit prices are rescaled only when a visible formatted price confirms the division. The extension never calls private marketplace endpoints.

### Shopee-specific reader

- Reads the public embedded product state (`__NEXT_DATA__` / `__INITIAL_STATE__` / JSON scripts) when present.
- Extracts shop/item IDs from both `-i.shop.item` and `/product/shop/item` URLs.
- Maps tier variations + models into variant attributes, price, original price, stock and external ID.
- Reads seller, rating, review count and sold count.
- Detects `-i.` product URLs and listing links; listing dedupe uses the item ID.
- Returns stable error codes: `challenge`, `rate_limited`, `requires_login`, `layout_changed`, `no_product_data`, `requires_browser`.
- Never solves or bypasses a challenge; it reports it so the operator can open the page normally.

## 6. Listing extraction

- Collects anchors matching product paths, scopes to the nearest card, extracts title/price/image and de-duplicates by canonical URL.
- Optional auto-scroll (max 8 steps, waits for height stability) then scrolls back to top.
- Actions:
  - **Send basic data** — immediately submits minimal product records through the normal product API.
  - **Queue for backend** — posts URLs to `/api/v1/extractions/batch`; the backend fetches only public pages and respects its SSRF rules.

## 7. Submission queue and reliability

- Sequential processing with per-item persistence.
- Retry on 429/5xx/network with exponential backoff (max 3 by default); validation errors fail fast.
- Idempotency key derived from the canonical URL; the server also merges by canonical URL.
- 24-hour duplicate window in `chrome.storage.local`.
- Pause/resume/cancel; badge shows pending count or `!` for failures.
- `sending` items older than two minutes are reset on restart; a one-minute alarm resumes interrupts.
- Local history keeps the last 50 outcomes.

Storage keys: `auth`, `settings`, `queue`, `submitted`, `history`.

## 8. Message protocol (internal)

Popup/content → background: `LOGIN`, `LOGOUT`, `GET_AUTH`, `REFRESH_AUTH`, `START_QUEUE`, `QUEUE_STATUS`, `PAUSE_QUEUE`, `RESUME_QUEUE`, `CANCEL_QUEUE`, `SUBMIT_PRODUCT`, `ENQUEUE_URLS`, `GET_HISTORY`, `GET_SETTINGS`, `SAVE_SETTINGS`, `LIST_TOKENS`, `REVOKE_TOKEN`, `OPEN_OPTIONS`.

Popup → content: `DETECT`, `EXTRACT_PRODUCT`, `COLLECT_LISTING` (with `autoScroll`), `PING`.

Responses always use `{ ok: true, … }` or `{ ok: false, error, code? }`. No `eval`, no remote code.

## 9. Build and load

```powershell
cd extension
npm ci
npm run build        # dist/
npm run verify       # typecheck + 29 tests + build
```

`chrome://extensions` → Developer mode → **Load unpacked** → `extension/dist`.

Icons (`icons/icon16.png` … `icon128.png`) are generated by `scripts/make-icons.ps1` and copied into `dist/icons` by the build; `manifest.json` declares both `icons` and `action.default_icon`.

### Chrome Web Store submission

Draft listing copy, permission justifications, four 1280×800 screenshots and a 440×280 promo tile are in `deploy/chrome-store/`. Regenerate the screenshots with `cd web && node scripts/store-assets.mjs`.

Before submitting, confirm:

1. The 128×128 store icon (`extension/icons/icon128.png`), screenshots and promo tile are uploaded.
2. The privacy policy URL is live — the dashboard serves `/privacy`.
3. The single-purpose description says extraction is user-initiated.
4. The permission justification explains why `<all_urls>` is required for arbitrary stores the user chooses.

Submission and review are **NOT VERIFIED** here; no listing was published.

For a release artifact:

```powershell
npm run package      # runs build then scripts/zip.mjs
```


## 10. Tests

```powershell
npm test
```

Suites:

- `tests/extractor.test.ts` — JSON-LD, DOM heuristics, Shopee units, Shopify variants, detection, listing.
- `tests/shopee.test.ts` — URL IDs, embedded state, variants, micro-unit confirmation, challenge code, listing links.
- `tests/api.test.ts` — login, idempotency header, retry/backoff, 401 handling, validation failure, URL normalization.
- `tests/queue.test.ts` — retry success, non-retryable failure, dedupe, pause/cancel, stale recovery.

Current result: **29 tests across 4 files**. The tests use jsdom and never call a live marketplace.

## 11. Security and policy notes

- Reads public DOM/JSON-LD only.
- Does not bypass CAPTCHAs, logins, paywalls or anti-bot systems; challenges are reported.
- Does not read cookies, tokens or private account data.
- Never forwards page cookies to the API.
- Host permissions are broad by design; document this in the Chrome Web Store review and consider narrowing for a marketplace-specific build.

## 12. Known limitations

- Cross-origin iframes are not traversed (top frame only).
- Shadow DOM inside marketplace web components is not pierced.
- Backend URL queueing fails for sites that only render products client-side; use the extension's direct extraction instead.
- No built-in screenshot/annotation tools; product data only.
