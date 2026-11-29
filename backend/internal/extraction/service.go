// Package extraction orchestrates fetching, connector selection, normalization
// and persistence for both synchronous and queued extractions.
package extraction

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/billing"
	"universalscraper/internal/catalog"
	"universalscraper/internal/connectors"
	"universalscraper/internal/domain"
	"universalscraper/internal/extract"
	"universalscraper/internal/ids"
	"universalscraper/internal/products"
	"universalscraper/internal/queue"
	"universalscraper/internal/security"
)

type Service struct {
	db       *sql.DB
	fetcher  *security.Fetcher
	registry *connectors.Registry
	products *products.Service
	billing  *billing.Service
	queue    *queue.Queue
	log      *slog.Logger
	now      func() time.Time
	paceMu   sync.Mutex
	lastHost map[string]time.Time
}

func NewService(db *sql.DB, fetcher *security.Fetcher, registry *connectors.Registry,
	productSvc *products.Service, billingSvc *billing.Service, q *queue.Queue, log *slog.Logger) *Service {
	return &Service{db: db, fetcher: fetcher, registry: registry, products: productSvc, billing: billingSvc, queue: q, log: log, now: time.Now, lastHost: map[string]time.Time{}}
}

type Session struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenant_id"`
	UserID     *string    `json:"user_id,omitempty"`
	SourceID   *string    `json:"source_id,omitempty"`
	Mode       string     `json:"mode"`
	Status     string     `json:"status"`
	PageURL    string     `json:"page_url,omitempty"`
	Total      int        `json:"total"`
	Succeeded  int        `json:"succeeded"`
	Failed     int        `json:"failed"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type ExtractInput struct {
	URL       string `json:"url"`
	SourceID  string `json:"source_id,omitempty"`
	Connector string `json:"connector,omitempty"`
	HTML      string `json:"html,omitempty"`
}

type PreviewResult struct {
	Product          *domain.Product `json:"product"`
	CanonicalURL     string          `json:"canonical_url"`
	URLHash          string          `json:"url_hash"`
	Slug             string          `json:"slug"`
	QualityScore     int             `json:"quality_score"`
	MissingFields    []string        `json:"missing_fields"`
	DiscountPct      *float64        `json:"discount_pct,omitempty"`
	Connector        string          `json:"connector"`
	ConnectorVersion string          `json:"connector_version"`
	Warnings         []string        `json:"warnings"`
	RequiresBrowser  bool            `json:"requires_browser"`
}

type QueuedSession struct {
	Session *Session    `json:"session"`
	Jobs    []queue.Job `json:"jobs"`
}

// ------------------------------------------------------------------ sources --

type sourceConfig struct {
	id        string
	connector string
	config    json.RawMessage
	name      string
}

func (s *Service) loadSource(ctx context.Context, tenantID, sourceID string) (*sourceConfig, error) {
	var sc sourceConfig
	var cfg []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, connector, config, name FROM sources WHERE tenant_id=? AND id=?`, tenantID, sourceID).
		Scan(&sc.id, &sc.connector, &cfg, &sc.name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("source")
	}
	if err != nil {
		return nil, err
	}
	sc.config = cfg
	return &sc, nil
}

func (s *Service) chooseConnector(ctx context.Context, tenantID, connectorKey, sourceID string) (connectors.Connector, json.RawMessage, string, error) {
	key := strings.ToLower(strings.TrimSpace(connectorKey))
	var cfg json.RawMessage
	if sourceID != "" {
		sc, err := s.loadSource(ctx, tenantID, sourceID)
		if err == nil {
			cfg = sc.config
			if key == "" {
				key = sc.connector
			}
		}
	}
	if key == "custom" {
		c, err := connectors.NewCustom("custom", cfg)
		if err != nil {
			return nil, nil, "", apperr.InvalidField("connector", err.Error())
		}
		return c, cfg, "custom", nil
	}
	if key != "" && key != "auto" {
		c, ok := s.registry.Get(key)
		if !ok {
			return nil, nil, "", apperr.InvalidField("connector", fmt.Sprintf("unknown connector %q", key))
		}
		return c, cfg, key, nil
	}
	return nil, cfg, "", nil
}

// --------------------------------------------------------------- extraction --

// ExtractPage fetches (when HTML is absent) and runs the selected connector.
func (s *Service) ExtractPage(ctx context.Context, tenantID, sourceID, connectorKey, rawURL string, html []byte, contentType string) (build *connectors.BuildResult, norm *domain.Normalized, outErr error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return nil, nil, apperr.InvalidField("url", "a valid URL is required")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, nil, apperr.InvalidField("url", "only http and https URLs are supported")
	}
	healthConnector := strings.TrimSpace(connectorKey)
	healthHost := u.Hostname()
	defer func() {
		if healthHost == "" {
			return
		}
		connector := healthConnector
		if connector == "" || connector == "auto" {
			connector = "auto"
		}
		hctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.recordAdapterHealth(hctx, tenantID, connector, healthHost, outErr)
	}()
	chosen, cfg, key, err := s.chooseConnector(ctx, tenantID, connectorKey, sourceID)
	if err != nil {
		return nil, nil, err
	}
	fetchedAt := s.now().UTC()
	if len(html) == 0 {
		if err := s.waitHost(ctx, u.Hostname()); err != nil {
			return nil, nil, err
		}
		res, ferr := s.fetcher.Fetch(ctx, u.String(), nil, 0)
		if ferr != nil {
			return nil, nil, mapFetchError(ferr)
		}
		if res.Status >= 400 {
			return nil, nil, apperr.New(http.StatusBadGateway, "upstream_error", fmt.Sprintf("The target site returned HTTP %d", res.Status))
		}
		if !isHTMLContent(res.ContentType) {
			return nil, nil, apperr.New(http.StatusUnprocessableEntity, "unsupported_content", "The target URL did not return HTML")
		}
		html = res.Body
		contentType = res.ContentType
		u, _ = url.Parse(res.FinalURL)
		fetchedAt = res.FetchedAt
	} else if len(html) > 8<<20 {
		return nil, nil, apperr.ErrPayloadTooLarge
	}
	in := connectors.Input{URL: u, HTML: html, ContentType: contentType, SourceID: sourceID, Config: cfg, FetchedAt: fetchedAt}
	if chosen == nil {
		page, perr := extract.Parse(html, contentType, u)
		if perr != nil {
			return nil, nil, apperr.New(http.StatusUnprocessableEntity, "unsupported_content", "Could not parse the page HTML")
		}
		chosen = s.registry.Select(u, page)
		if key != "" && chosen != nil && chosen.Key() != key {
			// source requested a specific connector; honour it
			if c, ok := s.registry.Get(key); ok {
				chosen = c
			}
		}
	}
	if chosen == nil {
		return nil, nil, apperr.New(http.StatusUnprocessableEntity, "unsupported_site", "No connector can handle this page")
	}
	healthConnector = chosen.Key()
	prod, err := chosen.Extract(ctx, in)
	if err != nil {
		if errors.Is(err, extract.ErrNoProductData) {
			return nil, nil, apperr.WithDetails(apperr.New(http.StatusUnprocessableEntity, "no_product_data",
				"No product data could be extracted. The page may be unsupported or rendered dynamically."),
				map[string]any{"connector": chosen.Key(), "requires_browser": true})
		}
		if errors.Is(err, connectors.ErrSiteRequiresBrowser) {
			return nil, nil, apperr.WithDetails(apperr.New(http.StatusUnprocessableEntity, "requires_browser",
				"This site requires a browser-rendered DOM. Use the Chrome extension."),
				map[string]any{"connector": chosen.Key(), "requires_browser": true})
		}
		return nil, nil, apperr.New(http.StatusUnprocessableEntity, "extraction_failed", err.Error())
	}
	prod.Connector = chosen.Key()
	prod.ExtractedAt = fetchedAt
	norm, nerr := s.products.Preview(prod)
	if nerr != nil {
		return nil, nil, nerr
	}
	return &connectors.BuildResult{Product: prod, Connector: chosen.Key(), Version: chosen.Version()}, norm, nil
}

func isHTMLContent(ct string) bool {
	ct = strings.ToLower(ct)
	if ct == "" {
		return true
	}
	return strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") ||
		strings.Contains(ct, "text/plain") || strings.Contains(ct, "application/json")
}

func mapFetchError(err error) error {
	switch {
	case errors.Is(err, security.ErrBlockedTarget), errors.Is(err, security.ErrInvalidScheme):
		return apperr.New(http.StatusUnprocessableEntity, "blocked_target", "This URL resolves to a private or disallowed address")
	case errors.Is(err, security.ErrTooManyRedirect):
		return apperr.New(http.StatusBadGateway, "too_many_redirects", "The target redirected too many times")
	case errors.Is(err, security.ErrBodyTooLarge):
		return apperr.New(http.StatusRequestEntityTooLarge, "upstream_too_large", "The target page exceeds the size limit")
	default:
		return apperr.New(http.StatusBadGateway, "fetch_failed", "Could not fetch the target page")
	}
}

// ----------------------------------------------------------------- sessions --

func (s *Service) createSession(ctx context.Context, tenantID, userID, sourceID, mode, pageURL string, total int) (*Session, error) {
	id := ids.New()
	var src any
	if sourceID != "" {
		src = sourceID
	}
	var usr any
	if userID != "" {
		usr = userID
	}
	status := "pending"
	if total == 0 {
		status = "running"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO extraction_sessions
		(id, tenant_id, user_id, source_id, mode, status, page_url, total, started_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3), UTC_TIMESTAMP(3))`,
		id, tenantID, usr, src, mode, status, pageURL, total)
	if err != nil {
		return nil, err
	}
	return s.GetSession(ctx, tenantID, id)
}

func (s *Service) GetSession(ctx context.Context, tenantID, id string) (*Session, error) {
	var x Session
	var userID, sourceID, pageURL sql.NullString
	var started, finished sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT id, tenant_id, user_id, source_id, mode, status, page_url,
		total, succeeded, failed, started_at, finished_at, created_at, updated_at
		FROM extraction_sessions WHERE tenant_id=? AND id=?`, tenantID, id).
		Scan(&x.ID, &x.TenantID, &userID, &sourceID, &x.Mode, &x.Status, &pageURL, &x.Total, &x.Succeeded,
			&x.Failed, &started, &finished, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("extraction session")
	}
	if err != nil {
		return nil, err
	}
	if userID.Valid {
		x.UserID = &userID.String
	}
	if sourceID.Valid {
		x.SourceID = &sourceID.String
	}
	x.PageURL = pageURL.String
	if started.Valid {
		t := started.Time
		x.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		x.FinishedAt = &t
	}
	return &x, nil
}

// ExtractOne performs a synchronous single-product extraction and persists it.
func (s *Service) ExtractOne(ctx context.Context, tenantID, userID, sourceID, connector, rawURL, submittedHTML string) (*products.UpsertResult, *Session, error) {
	sess, err := s.createSession(ctx, tenantID, userID, sourceID, "single", rawURL, 1)
	if err != nil {
		return nil, nil, err
	}
	build, _, err := s.ExtractPage(ctx, tenantID, sourceID, connector, rawURL, []byte(submittedHTML), "text/html")
	if err != nil {
		s.finishSession(ctx, sess.ID, false)
		return nil, sess, err
	}
	var sid *string
	if sourceID != "" {
		sid = &sourceID
	}
	res, _, ierr := s.products.Ingest(ctx, tenantID, sid, products.Actor{UserID: userID, Type: "user"}, build.Product, true)
	if ierr != nil {
		s.finishSession(ctx, sess.ID, false)
		return nil, sess, ierr
	}
	s.finishSession(ctx, sess.ID, true)
	sess, _ = s.GetSession(ctx, tenantID, sess.ID)
	return res, sess, nil
}

func (s *Service) finishSession(ctx context.Context, id string, ok bool) {
	if ok {
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_sessions SET status='completed', succeeded=succeeded+1,
			finished_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3) WHERE id=?`, id)
		return
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE extraction_sessions SET status='failed', failed=failed+1,
		finished_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3) WHERE id=?`, id)
}

// EnqueueBatch validates URLs and queues one job per product, consuming one
// credit per URL atomically with the job inserts.
func (s *Service) EnqueueBatch(ctx context.Context, tenantID, userID, sourceID, connector string, urlsList []string) (*QueuedSession, error) {
	if len(urlsList) == 0 {
		return nil, apperr.InvalidField("urls", "at least one URL is required")
	}
	if len(urlsList) > 200 {
		return nil, apperr.InvalidField("urls", "at most 200 URLs per batch")
	}
	seen := map[string]bool{}
	canonical := make([]string, 0, len(urlsList))
	for _, raw := range urlsList {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !security.IsPublicHTTPURL(raw) {
			return nil, apperr.InvalidField("urls", "one or more URLs are not publicly accessible http(s) URLs")
		}
		cu, hash, err := catalog.CanonicalURL(raw)
		if err != nil {
			return nil, apperr.InvalidField("urls", err.Error())
		}
		if seen[hash] {
			continue
		}
		seen[hash] = true
		canonical = append(canonical, cu)
	}
	if len(canonical) == 0 {
		return nil, apperr.InvalidField("urls", "no valid URLs provided")
	}
	if sourceID != "" {
		if _, err := s.loadSource(ctx, tenantID, sourceID); err != nil {
			return nil, err
		}
	}
	ent, err := s.billing.ForTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if ent.MaxConcurrent <= 0 {
		return nil, apperr.New(402, "quota_exceeded", "Your plan does not allow background extraction")
	}
	sess, err := s.createSession(ctx, tenantID, userID, sourceID, "batch", "", len(canonical))
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	meter, merr := s.billing.MeterTx(ctx, tx, tenantID)
	if merr != nil {
		_ = tx.Rollback()
		return nil, merr
	}
	if _, cerr := meter.ConsumeCredit(int64(len(canonical)), "extraction_batch", sess.ID, userID); cerr != nil {
		_ = tx.Rollback()
		_ = s.markSession(ctx, sess.ID, "failed")
		return nil, cerr
	}
	if err := meter.ConsumeMetric(billing.MetricExtractions, int64(len(canonical))); err != nil {
		_ = tx.Rollback()
		_ = s.markSession(ctx, sess.ID, "failed")
		return nil, err
	}
	jobIDs := make([]string, 0, len(canonical))
	for _, cu := range canonical {
		jobID := ids.New()
		payload := map[string]any{"url": cu, "source_id": sourceID, "connector": connector, "session_id": sess.ID}
		if _, err := s.queue.EnqueueTx(ctx, tx, queue.EnqueueInput{
			TenantID: tenantID, SessionID: sess.ID, Queue: "extraction", Type: "extraction.url",
			Payload: payload, MaxAttempts: 3, Deadline: 60 * time.Second,
			IdempotencyKey: "session:" + sess.ID + ":" + cu,
		}, jobID); err != nil {
			_ = tx.Rollback()
			_ = s.markSession(ctx, sess.ID, "failed")
			return nil, err
		}
		jobIDs = append(jobIDs, jobID)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE extraction_sessions SET status='running' WHERE id=?`, sess.ID); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	jobs, _, err := s.queue.List(ctx, tenantID, []string{"extraction.url"}, "", sess.ID, 200, 0)
	if err != nil {
		return nil, err
	}
	sess, _ = s.GetSession(ctx, tenantID, sess.ID)
	return &QueuedSession{Session: sess, Jobs: jobs}, nil
}

func (s *Service) markSession(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE extraction_sessions SET status=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, status, id)
	return err
}

func (s *Service) ListSessions(ctx context.Context, tenantID, status, mode string, limit, offset int) ([]Session, int, error) {
	where := []string{"tenant_id=?"}
	args := []any{tenantID}
	if status != "" {
		where = append(where, "status=?")
		args = append(args, status)
	}
	if mode != "" {
		where = append(where, "mode=?")
		args = append(args, mode)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM extraction_sessions WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT id, tenant_id, user_id, source_id, mode, status, page_url,
		total, succeeded, failed, started_at, finished_at, created_at, updated_at
		FROM extraction_sessions WHERE `+cond+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, args...) // #nosec G202 -- cond is built from fixed fragments; values are bound
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var x Session
		var userID, sourceID, pageURL sql.NullString
		var started, finished sql.NullTime
		if err := rows.Scan(&x.ID, &x.TenantID, &userID, &sourceID, &x.Mode, &x.Status, &pageURL, &x.Total,
			&x.Succeeded, &x.Failed, &started, &finished, &x.CreatedAt, &x.UpdatedAt); err != nil {
			return nil, 0, err
		}
		if userID.Valid {
			x.UserID = &userID.String
		}
		if sourceID.Valid {
			x.SourceID = &sourceID.String
		}
		x.PageURL = pageURL.String
		if started.Valid {
			t := started.Time
			x.StartedAt = &t
		}
		if finished.Valid {
			t := finished.Time
			x.FinishedAt = &t
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// SetSessionStatus pauses, resumes or cancels a session and its queued jobs.
func (s *Service) SetSessionStatus(ctx context.Context, tenantID, sessionID, action string) error {
	sess, err := s.GetSession(ctx, tenantID, sessionID)
	if err != nil {
		return err
	}
	switch action {
	case "pause":
		if sess.Status != "running" && sess.Status != "pending" {
			return apperr.New(409, "invalid_state", "Only running sessions can be paused")
		}
		if err := s.markSession(ctx, sessionID, "paused"); err != nil {
			return err
		}
	case "resume":
		if sess.Status != "paused" {
			return apperr.New(409, "invalid_state", "Only paused sessions can be resumed")
		}
		if err := s.markSession(ctx, sessionID, "running"); err != nil {
			return err
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE jobs SET run_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND session_id=? AND status='queued'`, tenantID, sessionID)
	case "cancel":
		if err := s.markSession(ctx, sessionID, "canceled"); err != nil {
			return err
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE jobs SET status='canceled', finished_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3)
			WHERE tenant_id=? AND session_id=? AND status IN ('queued','running')`, tenantID, sessionID)
	default:
		return apperr.InvalidField("action", "action must be pause, resume or cancel")
	}
	return nil
}

func (s *Service) SessionJobs(ctx context.Context, tenantID, sessionID string) ([]queue.Job, error) {
	jobs, _, err := s.queue.List(ctx, tenantID, []string{"extraction.url"}, "", sessionID, 500, 0)
	return jobs, err
}

// IngestFromWorker persists a queued extraction. Credits were consumed when the
// job was enqueued, so the worker must not charge again.
func (s *Service) IngestFromWorker(ctx context.Context, tenantID string, sourceID *string, p *domain.Product) (*products.UpsertResult, *domain.Normalized, error) {
	return s.products.Ingest(ctx, tenantID, sourceID, products.Actor{Type: "worker"}, p, false)
}

// Service exposes the product service for handlers that need previews.
func (s *Service) Products() *products.Service { return s.products }
