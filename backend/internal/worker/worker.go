// Package worker runs durable background jobs with graceful shutdown.
package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"strings"
	"sync"
	"time"

	"universalscraper/internal/billing"
	"universalscraper/internal/extraction"
	"universalscraper/internal/images"
	"universalscraper/internal/planning"
	"universalscraper/internal/queue"
	"universalscraper/internal/transfer"
	"universalscraper/internal/watchlist"
	"universalscraper/internal/woocommerce"
)

type Worker struct {
	q        *queue.Queue
	extract  *extraction.Service
	billing  *billing.Service
	transfer *transfer.Service
	images   *images.Service
	woo      *woocommerce.Service
	watch    *watchlist.Service
	planning *planning.Service
	db       *sql.DB
	log      *slog.Logger
	workers  int
	pollWait time.Duration
	now      func() time.Time
}

func New(q *queue.Queue, extract *extraction.Service, billingSvc *billing.Service, transferSvc *transfer.Service, imageSvc *images.Service, woo *woocommerce.Service, watch *watchlist.Service, plan *planning.Service, db *sql.DB, log *slog.Logger, workers int) *Worker {
	if workers <= 0 {
		workers = 4
	}
	return &Worker{q: q, extract: extract, billing: billingSvc, transfer: transferSvc, images: imageSvc, woo: woo, watch: watch, planning: plan, db: db, log: log, workers: workers, pollWait: 400 * time.Millisecond, now: time.Now}
}

// Run starts the pool and blocks until ctx is canceled. Every in-flight job
// finishes (or is cancelled by the context) before Run returns.
func (w *Worker) Run(ctx context.Context) error {
	w.log.Info("worker starting", "workers", w.workers)
	var wg sync.WaitGroup
	go w.scheduleLoop(ctx)
	for i := 0; i < w.workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			w.loop(ctx, fmt.Sprintf("worker-%d", id))
		}(i)
	}
	wg.Wait()
	w.log.Info("worker stopped")
	return nil
}

func (w *Worker) loop(ctx context.Context, workerID string) {
	queues := []string{"extraction", "images", "imports", "exports", "sync", "billing", "maintenance", "planning", "default"}
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		job, err := w.q.Claim(ctx, workerID, queues, 25)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			w.log.Error("claim job", "error", err)
			sleepCtx(ctx, time.Second)
			continue
		}
		if job == nil {
			sleepCtx(ctx, w.pollWait+time.Duration(rand.Intn(200))*time.Millisecond) // #nosec G404 -- polling jitter only, not a security decision
			continue
		}
		w.process(ctx, job)
	}
}

func (w *Worker) process(ctx context.Context, job *queue.Job) {
	log := w.log.With("job_id", job.ID, "tenant_id", job.TenantID, "type", job.Type)
	defer func() {
		if rec := recover(); rec != nil {
			log.Error("job panic", "panic", rec)
			w.requeueOrFail(ctx, job, fmt.Errorf("panic: %v", rec), log)
		}
	}()
	// Enforce the tenant's plan concurrency before doing any work.
	if ent, err := w.billing.ForTenant(ctx, job.TenantID); err == nil {
		var running int
		_ = w.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE tenant_id=? AND status='running'`, job.TenantID).Scan(&running)
		if running > ent.MaxConcurrent {
			w.q.Release(ctx, job.ID, 5*time.Second)
			log.Debug("tenant concurrency limit reached, rescheduled", "running", running, "limit", ent.MaxConcurrent)
			return
		}
	}
	var deadline time.Duration
	if job.DeadlineAt != nil {
		deadline = time.Until(*job.DeadlineAt)
		if deadline <= 0 {
			w.fail(ctx, job, errors.New("job deadline exceeded"), log)
			return
		}
	}
	jobCtx, cancel := jobTimeout(ctx, deadline)
	defer cancel()
	var result any
	var err error
	switch job.Type {
	case "extraction.url":
		result, err = w.handleExtraction(jobCtx, job)
	case "import.products":
		result, err = w.handleImport(jobCtx, job)
	case "export.products":
		result, err = w.handleExport(jobCtx, job)
	case "image.mirror":
		result, err = w.handleImage(jobCtx, job)
	case "billing.lifecycle":
		result, err = w.handleLifecycle(jobCtx, job)
	case "maintenance.purge":
		result, err = w.handleMaintenance(jobCtx, job)
	case "sync.products":
		result, err = w.handleSync(jobCtx, job)
	case "watch.refresh":
		result, err = w.handleWatchRefresh(jobCtx, job)
	case "woo.publish":
		result, err = w.handleWooPublish(jobCtx, job)
	case "woo.sync":
		result, err = w.handleWooPublish(jobCtx, job)
	case "planning.dispatch":
		result, err = w.handlePlanningDispatch(jobCtx, job)
	default:
		err = fmt.Errorf("unknown job type %q", job.Type)
	}
	if err != nil {
		if errors.Is(err, errJobDeferred) || errors.Is(err, errJobCanceled) {
			return
		}
		w.fail(ctx, job, err, log)
		return
	}
	if err := w.q.Complete(ctx, job.ID, result); err != nil {
		log.Error("complete job", "error", err)
	}
}

func jobTimeout(ctx context.Context, deadline time.Duration) (context.Context, context.CancelFunc) {
	limit := 2 * time.Minute
	if deadline > 0 && deadline < limit {
		limit = deadline
	}
	return context.WithTimeout(ctx, limit)
}

func (w *Worker) handleExtraction(ctx context.Context, job *queue.Job) (any, error) {
	var payload struct {
		URL       string `json:"url"`
		SourceID  string `json:"source_id"`
		Connector string `json:"connector"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, fmt.Errorf("invalid extraction payload: %w", err)
	}
	if payload.URL == "" {
		return nil, errors.New("extraction payload missing url")
	}
	if payload.SessionID != "" {
		var status string
		if err := w.db.QueryRowContext(ctx, `SELECT status FROM extraction_sessions WHERE id=? AND tenant_id=?`, payload.SessionID, job.TenantID).Scan(&status); err == nil {
			if status == "paused" {
				w.q.Release(ctx, job.ID, 15*time.Second)
				return nil, errJobDeferred
			}
			if status == "canceled" {
				w.q.MarkCanceled(ctx, job.ID)
				return nil, errJobCanceled
			}
		}
	}
	build, _, err := w.extract.ExtractPage(ctx, job.TenantID, payload.SourceID, payload.Connector, payload.URL, nil, "")
	if err != nil {
		return nil, err
	}
	var sid *string
	if payload.SourceID != "" {
		sid = &payload.SourceID
	}
	res, _, ierr := w.extract.IngestFromWorker(ctx, job.TenantID, sid, build.Product)
	if ierr != nil {
		return nil, ierr
	}
	w.countSession(ctx, payload.SessionID, true)
	return map[string]any{"product_id": res.Product.ID, "created": res.Created,
		"quality_score": res.Product.QualityScore}, nil
}

var (
	errJobDeferred = errors.New("job deferred")
	errJobCanceled = errors.New("job canceled")
)

func (w *Worker) handleImport(ctx context.Context, job *queue.Job) (any, error) {
	var payload struct {
		ImportID string `json:"import_id"`
		Path     string `json:"path"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, fmt.Errorf("invalid import payload: %w", err)
	}
	if payload.ImportID == "" || payload.Path == "" {
		return nil, errors.New("import payload missing import_id or path")
	}
	if err := w.transfer.ProcessImport(ctx, job.TenantID, payload.ImportID, payload.Path); err != nil {
		return nil, err
	}
	return map[string]any{"import_id": payload.ImportID}, nil
}

func (w *Worker) handleExport(ctx context.Context, job *queue.Job) (any, error) {
	var payload struct {
		ExportID string `json:"export_id"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, fmt.Errorf("invalid export payload: %w", err)
	}
	if payload.ExportID == "" {
		return nil, errors.New("export payload missing export_id")
	}
	if err := w.transfer.RunExport(ctx, job.TenantID, payload.ExportID); err != nil {
		return nil, err
	}
	return map[string]any{"export_id": payload.ExportID}, nil
}

func (w *Worker) handleImage(ctx context.Context, job *queue.Job) (any, error) {
	var payload struct {
		ProductID string `json:"product_id"`
		URL       string `json:"url"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, fmt.Errorf("invalid image payload: %w", err)
	}
	if payload.ProductID == "" || payload.URL == "" {
		return nil, errors.New("image payload missing product_id or url")
	}
	if err := w.images.Mirror(ctx, job.TenantID, payload.ProductID, payload.URL); err != nil {
		return nil, err
	}
	return map[string]any{"product_id": payload.ProductID}, nil
}

func (w *Worker) countSession(ctx context.Context, sessionID string, ok bool) {
	if sessionID == "" {
		return
	}
	if ok {
		_, _ = w.db.ExecContext(ctx, `UPDATE extraction_sessions SET succeeded=succeeded+1,
			status=IF(succeeded+failed>=total AND total>0, 'completed', status), updated_at=UTC_TIMESTAMP(3) WHERE id=?`, sessionID)
		return
	}
	_, _ = w.db.ExecContext(ctx, `UPDATE extraction_sessions SET failed=failed+1,
		status=IF(succeeded+failed>=total AND total>0, IF(succeeded=0,'failed','completed'), status), updated_at=UTC_TIMESTAMP(3) WHERE id=?`, sessionID)
}

func (w *Worker) fail(ctx context.Context, job *queue.Job, cause error, log *slog.Logger) {
	if errors.Is(cause, errJobDeferred) || errors.Is(cause, errJobCanceled) {
		return
	}
	if isPermanent(cause) {
		_, _ = w.db.ExecContext(ctx, `UPDATE jobs SET status='dead', last_error=?, finished_at=UTC_TIMESTAMP(3),
			updated_at=UTC_TIMESTAMP(3), locked_by=NULL, locked_at=NULL WHERE id=?`, truncate(cause.Error(), 2000), job.ID)
		log.Warn("job failed permanently", "error", cause)
		var sid string
		var payload struct {
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal(job.Payload, &payload) == nil && payload.SessionID != "" {
			sid = payload.SessionID
			w.countSession(ctx, sid, false)
		}
		return
	}
	status, retryAt := w.q.Fail(ctx, job, cause)
	log.Warn("job failed", "error", cause, "status", status, "retry_at", retryAt)
	if status == "dead" {
		var payload struct {
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal(job.Payload, &payload) == nil && payload.SessionID != "" {
			w.countSession(ctx, payload.SessionID, false)
		}
	}
}

func (w *Worker) requeueOrFail(ctx context.Context, job *queue.Job, cause error, log *slog.Logger) {
	status, _ := w.q.Fail(ctx, job, cause)
	log.Error("job requeued after panic", "status", status)
}

func isPermanent(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{"no_product_data", "requires_browser", "blocked_target", "unsupported_content", "invalid extraction payload", "quota_exceeded", "insufficient_credits", "unsupported_site"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
