package worker

import (
	"context"
	"database/sql"
	"time"

	"universalscraper/internal/ids"
	"universalscraper/internal/queue"
)

// scheduleLoop enqueues periodic maintenance jobs exactly once per window using
// idempotency keys. It exits with the worker context.
func (w *Worker) scheduleLoop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	w.enqueueDue(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.enqueueDue(ctx)
		}
	}
}

func (w *Worker) enqueueDue(ctx context.Context) {
	systemTenant := w.systemTenantID(ctx)
	if systemTenant == "" {
		return
	}
	now := time.Now().UTC()
	day := now.Format("2006-01-02")
	hour := now.Format("2006-01-02-15")
	minute := now.Format("2006-01-02-15-04")
	if _, _, err := w.q.Enqueue(ctx, queue.EnqueueInput{
		TenantID: systemTenant, Queue: "billing", Type: "billing.lifecycle",
		Payload: map[string]any{"date": day}, MaxAttempts: 3,
		IdempotencyKey: "billing.lifecycle:" + day,
	}); err != nil {
		w.log.Warn("schedule billing lifecycle", "error", err)
	}
	if _, _, err := w.q.Enqueue(ctx, queue.EnqueueInput{
		TenantID: systemTenant, Queue: "maintenance", Type: "maintenance.purge",
		Payload: map[string]any{"hour": hour}, MaxAttempts: 2,
		IdempotencyKey: "maintenance.purge:" + hour,
	}); err != nil {
		w.log.Warn("schedule maintenance", "error", err)
	}
	if _, _, err := w.q.Enqueue(ctx, queue.EnqueueInput{
		TenantID: systemTenant, Queue: "sync", Type: "sync.products",
		Payload: map[string]any{"date": day}, MaxAttempts: 2,
		IdempotencyKey: "sync.products:" + day,
	}); err != nil {
		w.log.Warn("schedule product sync", "error", err)
	}
	if _, _, err := w.q.Enqueue(ctx, queue.EnqueueInput{
		TenantID: systemTenant, Queue: "sync", Type: "watch.refresh",
		Payload: map[string]any{"hour": hour}, MaxAttempts: 2,
		IdempotencyKey: "watch.refresh:" + hour,
	}); err != nil {
		w.log.Warn("schedule watch refresh", "error", err)
	}
	if _, _, err := w.q.Enqueue(ctx, queue.EnqueueInput{
		TenantID: systemTenant, Queue: "planning", Type: "planning.dispatch",
		Payload: map[string]any{"minute": minute}, MaxAttempts: 2,
		IdempotencyKey: "planning.dispatch:" + minute,
	}); err != nil {
		w.log.Warn("schedule planning dispatch", "error", err)
	}
	if n, err := w.q.RecoverStale(ctx, 10*time.Minute); err == nil && n > 0 {
		w.log.Warn("recovered stale jobs", "count", n)
	}
}

func (w *Worker) systemTenantID(ctx context.Context) string {
	var id string
	if err := w.db.QueryRowContext(ctx, `SELECT id FROM tenants WHERE slug IN ('platform','system') AND status='active' ORDER BY slug='platform' DESC LIMIT 1`).Scan(&id); err == nil {
		return id
	}
	return ""
}

func (w *Worker) handleLifecycle(ctx context.Context, job *queue.Job) (any, error) {
	res, err := w.billing.RunLifecycle(ctx)
	if err != nil {
		return nil, err
	}
	w.log.Info("billing lifecycle completed", "downgraded", res.Downgraded, "invoices", res.Invoices)
	return res, nil
}

func (w *Worker) handleMaintenance(ctx context.Context, job *queue.Job) (any, error) {
	removed, err := w.q.Purge(ctx, 30*24*time.Hour)
	if err != nil {
		return nil, err
	}
	res, err := w.db.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE expires_at < UTC_TIMESTAMP(3)`)
	if err != nil {
		return nil, err
	}
	idemRemoved, _ := res.RowsAffected()
	exp, err := w.db.ExecContext(ctx, `UPDATE exports SET status='expired' WHERE status='completed'
		AND expires_at IS NOT NULL AND expires_at < UTC_TIMESTAMP(3)`)
	if err != nil {
		return nil, err
	}
	expired, _ := exp.RowsAffected()
	rl, err := w.db.ExecContext(ctx, `DELETE FROM rate_limit_counters WHERE expires_at < UTC_TIMESTAMP(3)`)
	if err != nil {
		return nil, err
	}
	rateLimited, _ := rl.RowsAffected()
	resetPurged, err := purgeTable(ctx, w.db, `password_reset_tokens`, `expires_at < UTC_TIMESTAMP(3)`)
	if err != nil {
		return nil, err
	}
	verifyPurged, err := purgeTable(ctx, w.db, `email_verification_tokens`, `expires_at < UTC_TIMESTAMP(3)`)
	if err != nil {
		return nil, err
	}
	refreshPurged, err := purgeTable(ctx, w.db, `refresh_tokens`, `expires_at < UTC_TIMESTAMP(3)`)
	if err != nil {
		return nil, err
	}
	pricePurged, err := purgeTable(ctx, w.db, `product_price_history`, `captured_at < DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 730 DAY)`)
	if err != nil {
		return nil, err
	}
	healthPurged, err := purgeTable(ctx, w.db, `adapter_health`, `updated_at < DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 180 DAY)`)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"jobs_purged": removed, "idempotency_purged": idemRemoved, "exports_expired": expired,
		"rate_limit_purged": rateLimited, "reset_tokens_purged": resetPurged,
		"verify_tokens_purged": verifyPurged, "refresh_tokens_purged": refreshPurged,
		"price_history_purged": pricePurged, "adapter_health_purged": healthPurged,
	}, nil
}

// purgeTable only accepts a fixed internal table name and a constant predicate;
// callers never pass user input.
func purgeTable(ctx context.Context, db *sql.DB, table, predicate string) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+predicate) // #nosec G202 -- internal constants only
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// handleSync enqueues re-extraction for products whose source has a configured
// sync interval and whose last sync is older than that interval. It is bounded
// per tenant per day and consumes credits through the normal batch path.
func (w *Worker) handleSync(ctx context.Context, job *queue.Job) (any, error) {
	rows, err := w.db.QueryContext(ctx, `SELECT s.tenant_id,
		CAST(JSON_UNQUOTE(JSON_EXTRACT(s.setting_value, '$')) AS UNSIGNED)
		FROM settings s WHERE s.setting_key='sync_interval_hours'
		AND CAST(JSON_UNQUOTE(JSON_EXTRACT(s.setting_value, '$')) AS UNSIGNED) > 0`)
	if err != nil {
		return nil, err
	}
	type tenantSync struct {
		TenantID string
		Hours    int
	}
	var tenants []tenantSync
	for rows.Next() {
		var t tenantSync
		if err := rows.Scan(&t.TenantID, &t.Hours); err == nil {
			tenants = append(tenants, t)
		}
	}
	_ = rows.Close()

	queued, skipped := 0, 0
	for _, t := range tenants {
		prows, err := w.db.QueryContext(ctx, `SELECT source_url FROM products
			WHERE tenant_id=? AND deleted_at IS NULL AND status='active' AND source_id IS NOT NULL
			AND (last_synced_at IS NULL OR last_synced_at < DATE_SUB(UTC_TIMESTAMP(3), INTERVAL ? HOUR))
			ORDER BY COALESCE(last_synced_at, created_at) ASC LIMIT 50`, t.TenantID, t.Hours)
		if err != nil {
			w.log.Warn("sync query failed", "tenant", t.TenantID, "error", err)
			continue
		}
		var urls []string
		for prows.Next() {
			var url string
			if prows.Scan(&url) == nil && url != "" {
				urls = append(urls, url)
			}
		}
		_ = prows.Close()
		if len(urls) == 0 {
			continue
		}
		if _, err := w.extract.EnqueueBatch(ctx, t.TenantID, "", "", "", urls); err != nil {
			w.log.Warn("scheduled product sync skipped", "tenant", t.TenantID, "error", err)
			_, _ = w.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
				VALUES (?,?,'sync','Scheduled sync paused',?,'warning',UTC_TIMESTAMP(3))`,
				ids.New(), t.TenantID, "Scheduled re-sync could not queue products: "+err.Error())
			skipped += len(urls)
			continue
		}
		queued += len(urls)
	}
	return map[string]any{"tenants": len(tenants), "queued": queued, "skipped": skipped}, nil
}

// handlePlanningDispatch queues every publish schedule that is due.
func (w *Worker) handlePlanningDispatch(ctx context.Context, job *queue.Job) (any, error) {
	if w.planning == nil {
		return map[string]int{}, nil
	}
	res, err := w.planning.DispatchDue(ctx)
	if err != nil {
		return nil, err
	}
	if res["queued"] > 0 || res["failed"] > 0 {
		w.log.Info("planning dispatch", "queued", res["queued"], "failed", res["failed"], "done", res["done"])
	}
	return res, nil
}

// handleWatchRefresh enqueues re-extraction for due watchlist products.
func (w *Worker) handleWatchRefresh(ctx context.Context, job *queue.Job) (any, error) {
	if w.watch == nil {
		return map[string]any{"queued": 0}, nil
	}
	due, err := w.watch.Due(ctx, 500)
	if err != nil {
		return nil, err
	}
	hour := w.now().UTC().Format("2006-01-02-15")
	queued := 0
	for _, d := range due {
		if d.URL == "" {
			continue
		}
		payload := map[string]any{"url": d.URL}
		if d.SourceID != "" {
			payload["source_id"] = d.SourceID
		}
		_, _, err := w.q.Enqueue(ctx, queue.EnqueueInput{
			TenantID: d.TenantID, Queue: "extraction", Type: "extraction.url", MaxAttempts: 3,
			Payload: payload, IdempotencyKey: "watch:" + d.ProductID + ":" + hour,
		})
		if err != nil {
			w.log.Warn("watch refresh enqueue", "error", err, "product", d.ProductID)
			continue
		}
		w.watch.MarkQueued(ctx, d.TenantID, d.ProductID)
		queued++
	}
	return map[string]any{"due": len(due), "queued": queued}, nil
}

var _ = time.Now
