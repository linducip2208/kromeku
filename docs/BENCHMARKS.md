# Benchmarks and scale

No million-product benchmark has been executed. Do not claim 100k/1M/10M performance until measured on a defined dataset and host.

## 1. Current evidence

| Measurement | Result |
|---|---|
| Go test suite | 88 tests / 10 packages, ~25 s without race |
| Race suite | 0 data races, integration ~282 s |
| WooCommerce mock publish | 1 parent + 2 variations, create then update, measured by integration test |
| Product list | offset pagination with tenant/status/created indexes |
| Preflight | 4–5 queries per product (product, variants, images, mapping) — N+1 by design |
| Review queue | `NOT EXISTS` image check + quality/price predicates; needs an index when the table is large |

## 2. Design choices for scale

- Tenant-scoped indexes on products, jobs, mappings and history.
- Offset pagination today; cursor pagination is a future change for very deep pages.
- Bounded worker pools and per-tenant concurrency.
- Image downloads use bounded concurrency and streaming limits.
- Images live on disk, not in MySQL. S3/object storage is required for multi-instance.
- Publish preflight and variation sync are O(products) and O(variants); batch sizes are capped (500 products, 20 stores).

## 3. Reproducible commands

```powershell
# API latency smoke (the script prints per-step status)
.\scripts\smoke.ps1 -BaseUrl http://localhost:8080

# Database query plans
mysql -u root universal_scraper -e "EXPLAIN ANALYZE SELECT ... FROM products WHERE tenant_id=? AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 25;"

# Go micro-benchmarks (add _test.go benchmarks before trusting numbers)
cd backend
go test ./internal/woocommerce -bench=. -benchmem

# Race + coverage
$env:CGO_ENABLED=1; go test -race ./internal/... -coverprofile=cover.out
go tool cover -func=cover.out
```

## 4. Target dataset plan

| Step | Dataset | What to record |
|---|---|---|
| 1 | 100k products / 1 tenant | list p50/p95, preflight 100 products, memory RSS |
| 2 | 1M products / 10 tenants | same + review queue, job claim rate |
| 3 | 10M products (design target) | partition/archive plan, cursor pagination, queue throughput |

Record host CPU/RAM, MySQL version, buffer pool, Go version, dataset generator seed, and query plans. Publish the raw output, not only a summary.

## 5. Known bottlenecks to fix before 1M

1. Offset pagination on deep pages.
2. Preflight N+1 queries.
3. Review queue `NOT EXISTS` scan.
4. Price history and adapter health growth without partitioning.
5. Local image storage and single-node queue.
6. No published observability for publish latency/success rate.
