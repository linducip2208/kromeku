# Kromeku TODO

Living backlog. Scope: marketplace scraping → review → WooCommerce publishing.
ERP/POS modules are out of scope and stay hidden.

## Next

- [ ] Proration and credit balance for mid-period upgrades.
- [ ] Add-ons and top-ups: extra credits, seats, stores, storage.
- [ ] Coupons, promo codes and referral credits.
- [ ] Admin-initiated refunds and credit notes (webhook refunds already record).
- [ ] Custom roles / permission matrix and per-store access.
- [ ] Workspace switcher (one login, multiple tenants).
- [ ] SSO/SAML + SCIM, only when a paying enterprise asks for it.
- [ ] Enforce 2FA for admins and add active-session management.
- [ ] Maker-checker approval for publish/unpublish/price changes.
- [ ] WooCommerce product payload: weight, dimensions, tags, custom attributes.
- [ ] Verify uploaded image attachments by ID before marking a publish as done.
- [ ] Live end-to-end verification against one real WooCommerce store.
- [ ] Live Shopee verification (public pages only; no anti-bot bypass).
- [ ] Narrow Chrome extension host permissions, then submit to the Web Store.
- [ ] Private repository before selling source access.
- [ ] Live payment provider verification (Midtrans/Xendit sandbox + production).
- [ ] Docker Compose smoke test on a clean machine.
- [ ] S3-compatible image mirroring.
- [ ] Observability stack (metrics, traces, alerting).
- [ ] Scale benchmark at 100k and 1M products.

## Done

- [x] Admin dashboard rebuilt from the supplied mockup.
- [x] Public landing page rebuilt from the supplied mockup.
- [x] Plan editor in the platform console (prices, limits, features, visibility).
- [x] Plan feature enforcement: `api_access`, `auto_sync`, `image_mirroring`.
- [x] Tax on checkout and renewal invoices (`TAX_RATE_PERCENT`).
- [x] Billing emails: invoice, paid, failed, refunded, downgraded.
- [x] Owner transfer with stored-role re-check and token revocation.
- [x] Fixed modal headers hidden behind the sticky topbar.
- [x] Shopee extension-first extraction with embedded state.
- [x] WooCommerce simple/variable publishing, variations, update-in-place.
- [x] Preflight, category mapping and suggestions, price markup/rounding.
- [x] Publish locks, unpublish, mapping ledger.
- [x] Remote price/stock diff.
- [x] Auto-sync per store (mapped products only).
- [x] Watchlist with hourly refresh and notifications.
- [x] Price/stock history including manual edits.
- [x] Adapter health, retention and fetch pacing.
