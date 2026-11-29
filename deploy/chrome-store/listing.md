# Chrome Web Store listing (draft)

Copy these values into the Chrome Web Store developer dashboard. Assets in this folder are drafts generated from the real application; review them before submitting.

## Identity

| Field | Value |
|---|---|
| Name (≤75 chars) | `Universal Scraper — Product Data Extractor` |
| Category | Productivity |
| Language | English (add Indonesian as a second listing if desired) |
| Homepage URL | `https://your-domain.example` |
| Support URL | `https://your-domain.example/troubleshooting` (deploy an equivalent page) |
| Privacy policy URL | `https://your-domain.example/privacy` |

## Short description (≤132 chars)

```text
Send public product data from the page you are viewing into your own Universal Scraper workspace.
```

## Detailed description

```text
Universal Scraper turns the product page you are already looking at into structured catalog data in your own workspace.

HOW IT WORKS
1. Open any product page in Chrome.
2. Click the Universal Scraper icon and review the detected title, price, currency, SKU, images and variants.
3. Submit it to your workspace. The product is normalized, de-duplicated and stored under your account.

WHAT YOU GET
• One universal product schema across stores, so prices, stock and variants line up.
• Listing collection: gather every product on a category page, review the selection, then submit once.
• Offline queue with retry, pause and resume, so a flaky connection does not lose your work.
• Change history for every product and a quality score that flags incomplete data.
• Optional integration with your own catalog, inventory and order reporting.

WHAT IT DOES NOT DO
• It does not bypass logins, paywalls, CAPTCHAs or anti-bot systems.
• It does not crawl in the background. Extraction is started by you on the page you are viewing.
• It does not collect data from pages you have not chosen to extract.
• It does not sell or share your data with advertisers.

REQUIREMENTS
You need a Universal Scraper workspace (self-hosted or hosted by the operator of this extension) and an account on that workspace. The extension connects to the API endpoint you configure.

DATA HANDLING
The extension sends the extracted product fields and your sign-in credentials to the API endpoint you configure. It stores your session token and pending queue in Chrome storage. No analytics or advertising SDKs are included. See the privacy policy for retention and deletion details.
```

## Single purpose statement

```text
Extract public product information from the page the user is viewing and submit it to the user's configured Universal Scraper workspace.
```

## Permission justification

| Permission | Justification |
|---|---|
| `storage` | Stores the configured API URL, session token, device label and the pending submission queue on the user's device. |
| `alarms` | Schedules queue retries and token refresh while the browser is open. |
| `activeTab` | Reads the page the user explicitly invoked the extension on. |
| `scripting` | Injects the extraction script into the active tab after a user action, for pages where the declared content script is not present. |
| `host_permissions: http://*/*, https://*/*` | The extension supports arbitrary stores chosen by the user, so the target host cannot be enumerated in advance. Requests are only made to the page the user is viewing and to the API endpoint they configured. |
| `content_scripts` on all URLs | Detects whether the current page is a product page and answers extraction requests. The script does not run extraction until the user opens the popup and confirms. |
| Remote code | **None.** All JavaScript is bundled in the package; `manifest_version: 3` forbids remote code. |

## Data usage disclosures

| Question | Answer |
|---|---|
| Collects personally identifiable information? | Yes — the account email and password are typed by the user and sent to their own configured API for authentication. |
| Collects health, financial, authentication or personal communications? | Authentication information (credentials for the user's own workspace). No payment data, health data or messages. |
| Collects website content? | Yes — the product fields from the page the user chooses to extract. |
| Sells data to third parties? | No. |
| Uses data for advertising or creditworthiness? | No. |
| Transfers data off-device? | Yes, only to the API endpoint configured by the user. |

## Assets

| Asset | File | Status |
|---|---|---|
| Store icon 128×128 | `../extension/icons/icon128.png` | ready |
| Screenshot 1 — dashboard overview | `screenshots/01-dashboard-overview.png` (1280×800) | ready |
| Screenshot 2 — product catalogue | `screenshots/02-product-catalogue.png` (1280×800) | ready |
| Screenshot 3 — orders | `screenshots/03-orders.png` (1280×800) | ready |
| Screenshot 4 — billing | `screenshots/04-billing.png` (1280×800) | ready |
| Small promo tile 440×280 | `promo-440x280.png` | ready |
| Extension popup/options shots | not generated | capture manually from `chrome://extensions` after loading `extension/dist`; automated loading of unpacked extensions failed in headless Chrome on the build host |

Regenerate the dashboard screenshots with:

```powershell
cd web
node scripts/store-assets.mjs http://localhost:8090
```

Regenerate the promo tile with:

```powershell
powershell -ExecutionPolicy Bypass -File scripts/make-store-tile.ps1
```

## Submission checklist

- [ ] Replace `your-domain.example` with the deployed HTTPS origin.
- [ ] Publish `/privacy` and confirm the URL loads without signing in.
- [ ] Review screenshots for customer data (the demo tenant is synthetic).
- [ ] Create the developer account and pay the one-time registration fee.
- [ ] Upload the ZIP from `cd extension && npm run build && npm run package` (or zip `dist/`).
- [ ] Fill the permission justifications above verbatim or more specifically.
- [ ] Submit and respond to reviewer questions.

**Status: NOT SUBMITTED.** No developer account was used and no review has occurred.
