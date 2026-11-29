# Kromeku TODO

Living backlog. Scope: marketplace scraping → review → WooCommerce publishing.
ERP/POS modules are out of scope and stay hidden.

## In progress

- [x] **Admin dashboard mockup** — rebuild `/overview` to match the supplied
      "Dasbor SaaS Kromeku" reference: welcome banner, four KPI cards, 30-day
      chart, scraping progress ring, connected-store list, activity feed, job
      queue, upgrade card and security strip. Illustration slots may use local
      ComfyUI output (`web/public/dashboard/`); CSS art is the fallback.

## Next

- [ ] Enforce plan gating for `api_access` and `image_mirroring` (both exist but
      are currently available on every plan; `HasFeature` has no callers).
- [ ] WooCommerce product payload: weight, dimensions, tags, custom attributes.
- [ ] Verify uploaded image attachments by ID before marking a publish as done.
- [ ] Live end-to-end verification against one real WooCommerce store.
- [ ] Live Shopee verification (public pages only; no anti-bot bypass).
- [ ] Narrow Chrome extension host permissions, then submit to the Web Store.
- [ ] Private repository before selling source access.
- [ ] Live payment provider verification (current billing is plan + credits only).
- [ ] Docker Compose smoke test on a clean machine.
- [ ] S3-compatible image mirroring.
- [ ] Observability stack (metrics, traces, alerting).
- [ ] Scale benchmark at 100k and 1M products.

## Done

- [x] Shopee extension-first extraction with embedded state.
- [x] WooCommerce simple/variable publishing, variations, update-in-place.
- [x] Preflight, category mapping and suggestions, price markup/rounding.
- [x] Publish locks, unpublish, mapping ledger.
- [x] Remote price/stock diff.
- [x] Auto-sync per store (mapped products only).
- [x] Watchlist with hourly refresh and notifications.
- [x] Price/stock history including manual edits.
- [x] Adapter health, retention and fetch pacing.
- [x] Public landing page rebuilt from the supplied mockup.
