// Package planning implements campaigns, scheduled publishing and workspace
// tasks. Scheduling reuses the WooCommerce publisher, so every scheduled item
// goes through the same preflight and publish locks as a manual publish.
package planning

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/billing"
	"universalscraper/internal/ids"
)

// EnqueuePublish is the narrow dependency the scheduler needs from the
// WooCommerce module. It returns how many product/store pairs were queued.
type EnqueuePublish func(ctx context.Context, tenantID string, storeIDs, productIDs []string, status string) (int, error)

type Service struct {
	db      *sql.DB
	billing *billing.Service
	publish EnqueuePublish
	now     func() time.Time
}

func NewService(db *sql.DB, billingSvc *billing.Service, publish EnqueuePublish) *Service {
	return &Service{db: db, billing: billingSvc, publish: publish, now: time.Now}
}

type Campaign struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	Status          string     `json:"status"`
	StartsOn        string     `json:"starts_on,omitempty"`
	EndsOn          string     `json:"ends_on,omitempty"`
	TargetStoreID   string     `json:"target_store_id,omitempty"`
	TargetMarginPct float64    `json:"target_margin_pct"`
	ProductCount    int        `json:"product_count"`
	PublishedCount  int        `json:"published_count"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	Products        []CampItem `json:"products,omitempty"`
}

type CampItem struct {
	ProductID   string  `json:"product_id"`
	Title       string  `json:"title"`
	Price       float64 `json:"price"`
	Currency    string  `json:"currency"`
	Status      string  `json:"status"`
	TargetPrice float64 `json:"target_price,omitempty"`
	Note        string  `json:"note"`
}

type Schedule struct {
	ID           string     `json:"id"`
	ProductID    string     `json:"product_id"`
	ProductTitle string     `json:"product_title"`
	StoreID      string     `json:"store_id"`
	StoreName    string     `json:"store_name"`
	CampaignID   string     `json:"campaign_id,omitempty"`
	CampaignName string     `json:"campaign_name,omitempty"`
	RunAt        time.Time  `json:"run_at"`
	Status       string     `json:"status"`
	Attempts     int        `json:"attempts"`
	LastError    string     `json:"last_error,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

type Task struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	EntityType  string     `json:"entity_type,omitempty"`
	EntityID    string     `json:"entity_id,omitempty"`
	AssigneeID  string     `json:"assignee_id,omitempty"`
	Assignee    string     `json:"assignee,omitempty"`
	DueAt       *time.Time `json:"due_at,omitempty"`
	Priority    string     `json:"priority"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type Summary struct {
	Scheduled      int `json:"scheduled"`
	OpenTasks      int `json:"open_tasks"`
	OverdueTasks   int `json:"overdue_tasks"`
	ActiveCampaign int `json:"active_campaigns"`
}

// ------------------------------------------------------------ campaigns ----

func (s *Service) Campaigns(ctx context.Context, tenantID, status string) ([]Campaign, error) {
	q := `SELECT c.id, c.name, c.description, c.status, c.starts_on, c.ends_on,
		COALESCE(c.target_store_id,''), COALESCE(c.target_margin_pct,0), c.created_at, c.updated_at,
		(SELECT COUNT(*) FROM campaign_products cp WHERE cp.campaign_id=c.id),
		(SELECT COUNT(*) FROM campaign_products cp WHERE cp.campaign_id=c.id AND cp.status='published')
		FROM campaigns c WHERE c.tenant_id=?`
	args := []any{tenantID}
	if status != "" {
		q += " AND c.status=?"
		args = append(args, status)
	}
	q += " ORDER BY c.created_at DESC LIMIT 200"
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Campaign{}
	for rows.Next() {
		var c Campaign
		var starts, ends sql.NullTime
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.Status, &starts, &ends,
			&c.TargetStoreID, &c.TargetMarginPct, &c.CreatedAt, &c.UpdatedAt, &c.ProductCount, &c.PublishedCount); err != nil {
			return nil, err
		}
		if starts.Valid {
			c.StartsOn = starts.Time.Format("2006-01-02")
		}
		if ends.Valid {
			c.EndsOn = ends.Time.Format("2006-01-02")
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) Campaign(ctx context.Context, tenantID, id string) (*Campaign, error) {
	var c Campaign
	var starts, ends sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT c.id, c.name, c.description, c.status, c.starts_on, c.ends_on,
		COALESCE(c.target_store_id,''), COALESCE(c.target_margin_pct,0), c.created_at, c.updated_at,
		(SELECT COUNT(*) FROM campaign_products cp WHERE cp.campaign_id=c.id),
		(SELECT COUNT(*) FROM campaign_products cp WHERE cp.campaign_id=c.id AND cp.status='published')
		FROM campaigns c WHERE c.tenant_id=? AND c.id=?`, tenantID, id).
		Scan(&c.ID, &c.Name, &c.Description, &c.Status, &starts, &ends, &c.TargetStoreID,
			&c.TargetMarginPct, &c.CreatedAt, &c.UpdatedAt, &c.ProductCount, &c.PublishedCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("campaign")
	}
	if err != nil {
		return nil, err
	}
	if starts.Valid {
		c.StartsOn = starts.Time.Format("2006-01-02")
	}
	if ends.Valid {
		c.EndsOn = ends.Time.Format("2006-01-02")
	}
	items, err := s.CampaignProducts(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	c.Products = items
	return &c, nil
}

func (s *Service) CampaignProducts(ctx context.Context, tenantID, campaignID string) ([]CampItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cp.product_id, p.title, COALESCE(p.price,0), p.currency,
		cp.status, COALESCE(cp.target_price,0), cp.note
		FROM campaign_products cp
		JOIN campaigns c ON c.id=cp.campaign_id AND c.tenant_id=?
		JOIN products p ON p.id=cp.product_id AND p.deleted_at IS NULL
		WHERE cp.campaign_id=? ORDER BY cp.added_at ASC`, tenantID, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CampItem{}
	for rows.Next() {
		var it CampItem
		if err := rows.Scan(&it.ProductID, &it.Title, &it.Price, &it.Currency, &it.Status, &it.TargetPrice, &it.Note); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

type CampaignInput struct {
	Name            string  `json:"name"`
	Description     string  `json:"description"`
	Status          string  `json:"status"`
	StartsOn        string  `json:"starts_on"`
	EndsOn          string  `json:"ends_on"`
	TargetStoreID   string  `json:"target_store_id"`
	TargetMarginPct float64 `json:"target_margin_pct"`
}

func validCampaignStatus(s string) bool {
	switch s {
	case "draft", "active", "completed", "archived":
		return true
	}
	return false
}

func (s *Service) CreateCampaign(ctx context.Context, tenantID, userID string, in CampaignInput) (*Campaign, error) {
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 || len(in.Name) > 160 {
		return nil, apperr.InvalidField("name", "name must be 2-160 characters")
	}
	if in.Status == "" {
		in.Status = "draft"
	}
	if !validCampaignStatus(in.Status) {
		return nil, apperr.InvalidField("status", "status must be draft, active, completed or archived")
	}
	if in.TargetStoreID != "" {
		if err := s.ensureStore(ctx, tenantID, in.TargetStoreID); err != nil {
			return nil, err
		}
	}
	now := s.now().UTC()
	id := ids.New()
	_, err := s.db.ExecContext(ctx, `INSERT INTO campaigns
		(id, tenant_id, name, description, status, starts_on, ends_on, target_store_id, target_margin_pct, created_by, created_at, updated_at)
		VALUES (?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),?,?)`,
		id, tenantID, in.Name, truncate(in.Description, 500), in.Status, in.StartsOn, in.EndsOn,
		in.TargetStoreID, in.TargetMarginPct, userID, now, now)
	if err != nil {
		return nil, err
	}
	return s.Campaign(ctx, tenantID, id)
}

func (s *Service) UpdateCampaign(ctx context.Context, tenantID, id string, in CampaignInput) (*Campaign, error) {
	current, err := s.Campaign(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) != "" {
		current.Name = strings.TrimSpace(in.Name)
	}
	if in.Description != "" {
		current.Description = in.Description
	}
	if in.Status != "" {
		if !validCampaignStatus(in.Status) {
			return nil, apperr.InvalidField("status", "invalid status")
		}
		current.Status = in.Status
	}
	if in.TargetStoreID != "" {
		if err := s.ensureStore(ctx, tenantID, in.TargetStoreID); err != nil {
			return nil, err
		}
		current.TargetStoreID = in.TargetStoreID
	}
	_, err = s.db.ExecContext(ctx, `UPDATE campaigns SET name=?, description=?, status=?,
		starts_on=NULLIF(?,''), ends_on=NULLIF(?,''), target_store_id=NULLIF(?,''),
		target_margin_pct=NULLIF(?,''), updated_at=? WHERE tenant_id=? AND id=?`,
		current.Name, truncate(current.Description, 500), current.Status,
		firstNonEmpty(in.StartsOn, current.StartsOn), firstNonEmpty(in.EndsOn, current.EndsOn),
		current.TargetStoreID, in.TargetMarginPct, s.now().UTC(), tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.Campaign(ctx, tenantID, id)
}

func (s *Service) DeleteCampaign(ctx context.Context, tenantID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM campaigns WHERE tenant_id=? AND id=?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("campaign")
	}
	return nil
}

func (s *Service) AddCampaignProducts(ctx context.Context, tenantID, campaignID string, productIDs []string) (int, error) {
	if _, err := s.Campaign(ctx, tenantID, campaignID); err != nil {
		return 0, err
	}
	if len(productIDs) == 0 {
		return 0, apperr.InvalidField("product_ids", "select at least one product")
	}
	if len(productIDs) > 500 {
		return 0, apperr.InvalidField("product_ids", "maximum 500 products per request")
	}
	added := 0
	now := s.now().UTC()
	for _, pid := range productIDs {
		if err := s.ensureProduct(ctx, tenantID, pid); err != nil {
			return added, err
		}
		res, err := s.db.ExecContext(ctx, `INSERT INTO campaign_products (campaign_id, product_id, status, added_at)
			VALUES (?,?,'planned',?) ON DUPLICATE KEY UPDATE note=note`, campaignID, pid, now)
		if err != nil {
			return added, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	return added, nil
}

func (s *Service) RemoveCampaignProduct(ctx context.Context, tenantID, campaignID, productID string) error {
	if _, err := s.Campaign(ctx, tenantID, campaignID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM campaign_products WHERE campaign_id=? AND product_id=?`, campaignID, productID)
	return err
}

// ------------------------------------------------------------ schedules ----

func (s *Service) Schedules(ctx context.Context, tenantID, status string, limit int) ([]Schedule, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT ps.id, ps.product_id, p.title, ps.store_id, st.name, COALESCE(ps.campaign_id,''),
		COALESCE(c.name,''), ps.run_at, ps.status, ps.attempts, COALESCE(ps.last_error,''), ps.created_at
		FROM publish_schedules ps
		JOIN products p ON p.id=ps.product_id
		JOIN woocommerce_stores st ON st.id=ps.store_id
		LEFT JOIN campaigns c ON c.id=ps.campaign_id
		WHERE ps.tenant_id=?`
	args := []any{tenantID}
	if status != "" {
		q += " AND ps.status=?"
		args = append(args, status)
	}
	q += " ORDER BY ps.run_at ASC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		var x Schedule
		if err := rows.Scan(&x.ID, &x.ProductID, &x.ProductTitle, &x.StoreID, &x.StoreName, &x.CampaignID,
			&x.CampaignName, &x.RunAt, &x.Status, &x.Attempts, &x.LastError, &x.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

type ScheduleInput struct {
	ProductID  string `json:"product_id"`
	StoreID    string `json:"store_id"`
	CampaignID string `json:"campaign_id"`
	RunAt      string `json:"run_at"`
}

func (s *Service) requireScheduling(ctx context.Context, tenantID string) error {
	if s.billing == nil {
		return nil
	}
	ok, err := s.billing.HasFeature(ctx, tenantID, "publish_scheduling")
	if err != nil {
		return err
	}
	if !ok {
		return apperr.New(http.StatusPaymentRequired, "plan_feature_required",
			"Scheduled publishing requires the Pro plan or higher.")
	}
	return nil
}

func (s *Service) CreateSchedule(ctx context.Context, tenantID, userID string, in ScheduleInput) (*Schedule, error) {
	if err := s.requireScheduling(ctx, tenantID); err != nil {
		return nil, err
	}
	if err := s.ensureProduct(ctx, tenantID, in.ProductID); err != nil {
		return nil, err
	}
	if err := s.ensureStore(ctx, tenantID, in.StoreID); err != nil {
		return nil, err
	}
	if in.CampaignID != "" {
		if _, err := s.Campaign(ctx, tenantID, in.CampaignID); err != nil {
			return nil, err
		}
	}
	runAt, err := parseWhen(in.RunAt)
	if err != nil {
		return nil, apperr.InvalidField("run_at", "use an RFC3339 timestamp")
	}
	if runAt.Before(s.now().UTC().Add(-time.Minute)) {
		return nil, apperr.InvalidField("run_at", "choose a time in the future")
	}
	id := ids.New()
	now := s.now().UTC()
	_, err = s.db.ExecContext(ctx, `INSERT INTO publish_schedules
		(id, tenant_id, product_id, store_id, campaign_id, run_at, status, attempts, created_by, created_at, updated_at)
		VALUES (?,?,?,?,NULLIF(?,''),?,'scheduled',0,NULLIF(?,''),?,?)`,
		id, tenantID, in.ProductID, in.StoreID, in.CampaignID, runAt, userID, now, now)
	if err != nil {
		return nil, err
	}
	list, err := s.Schedules(ctx, tenantID, "", 500)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return &Schedule{ID: id}, nil
}

func (s *Service) Reschedule(ctx context.Context, tenantID, id, runAt string) (*Schedule, error) {
	when, err := parseWhen(runAt)
	if err != nil {
		return nil, apperr.InvalidField("run_at", "use an RFC3339 timestamp")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE publish_schedules SET run_at=?, status='scheduled', last_error=NULL,
		updated_at=? WHERE tenant_id=? AND id=? AND status IN ('scheduled','failed','canceled')`,
		when, s.now().UTC(), tenantID, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, apperr.New(http.StatusConflict, "schedule_not_editable", "Only scheduled, failed or canceled items can be rescheduled")
	}
	return s.scheduleByID(ctx, tenantID, id)
}

func (s *Service) CancelSchedule(ctx context.Context, tenantID, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE publish_schedules SET status='canceled', updated_at=?
		WHERE tenant_id=? AND id=? AND status IN ('scheduled','queued')`, s.now().UTC(), tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New(http.StatusConflict, "schedule_not_cancelable", "This item can no longer be canceled")
	}
	return nil
}

func (s *Service) scheduleByID(ctx context.Context, tenantID, id string) (*Schedule, error) {
	var x Schedule
	err := s.db.QueryRowContext(ctx, `SELECT ps.id, ps.product_id, p.title, ps.store_id, st.name, COALESCE(ps.campaign_id,''),
		COALESCE(c.name,''), ps.run_at, ps.status, ps.attempts, COALESCE(ps.last_error,''), ps.created_at
		FROM publish_schedules ps JOIN products p ON p.id=ps.product_id
		JOIN woocommerce_stores st ON st.id=ps.store_id LEFT JOIN campaigns c ON c.id=ps.campaign_id
		WHERE ps.tenant_id=? AND ps.id=?`, tenantID, id).
		Scan(&x.ID, &x.ProductID, &x.ProductTitle, &x.StoreID, &x.StoreName, &x.CampaignID,
			&x.CampaignName, &x.RunAt, &x.Status, &x.Attempts, &x.LastError, &x.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("schedule")
	}
	if err != nil {
		return nil, err
	}
	return &x, nil
}

// DispatchDue enqueues every schedule that is due and reconciles items whose
// publish job has already finished. It is safe to run concurrently: each row is
// claimed with a status transition that only one worker can win.
func (s *Service) DispatchDue(ctx context.Context) (map[string]int, error) {
	now := s.now().UTC()
	result := map[string]int{"queued": 0, "failed": 0, "done": 0}
	if s.publish == nil {
		return result, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, tenant_id, product_id, store_id FROM publish_schedules
		WHERE status='scheduled' AND run_at <= ? ORDER BY run_at ASC LIMIT 200`, now)
	if err != nil {
		return nil, err
	}
	type due struct {
		ID, TenantID, ProductID, StoreID string
	}
	var items []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.ID, &d.TenantID, &d.ProductID, &d.StoreID); err == nil {
			items = append(items, d)
		}
	}
	_ = rows.Close()

	for _, d := range items {
		// Claim the row: only one dispatcher can move scheduled -> queued.
		res, err := s.db.ExecContext(ctx, `UPDATE publish_schedules SET status='queued', attempts=attempts+1, updated_at=?
			WHERE id=? AND status='scheduled'`, now, d.ID)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		queued, err := s.publish(ctx, d.TenantID, []string{d.StoreID}, []string{d.ProductID}, "")
		if err != nil || queued == 0 {
			msg := "publish was not queued"
			if err != nil {
				msg = err.Error()
			}
			_, _ = s.db.ExecContext(ctx, `UPDATE publish_schedules SET status='failed', last_error=?, updated_at=? WHERE id=?`,
				truncate(msg, 500), now, d.ID)
			result["failed"]++
			continue
		}
		result["queued"]++
	}

	// Reconcile queued items using the publisher's mapping ledger.
	res, err := s.db.ExecContext(ctx, `UPDATE publish_schedules ps
		JOIN woocommerce_product_map m ON m.store_id=ps.store_id AND m.product_id=ps.product_id AND m.tenant_id=ps.tenant_id
		SET ps.status = CASE WHEN m.status IN ('published','updated') THEN 'done' WHEN m.status='failed' THEN 'failed' ELSE ps.status END,
			ps.last_error = COALESCE(m.last_error, ps.last_error),
			ps.updated_at = ?
		WHERE ps.status='queued' AND m.last_synced_at IS NOT NULL AND m.last_synced_at >= ps.created_at`, now)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			result["done"] = int(n)
		}
	}
	return result, nil
}

// ---------------------------------------------------------------- tasks ----

func (s *Service) Tasks(ctx context.Context, tenantID, status, assignee string) ([]Task, error) {
	q := `SELECT t.id, t.title, t.description, t.entity_type, COALESCE(t.entity_id,''), COALESCE(t.assignee_id,''),
		COALESCE(u.name,''), t.due_at, t.priority, t.status, t.created_at, t.updated_at
		FROM tasks t LEFT JOIN users u ON u.id=t.assignee_id
		WHERE t.tenant_id=?`
	args := []any{tenantID}
	if status != "" {
		q += " AND t.status=?"
		args = append(args, status)
	}
	if assignee != "" {
		q += " AND t.assignee_id=?"
		args = append(args, assignee)
	}
	q += " ORDER BY (t.status='open') DESC, t.due_at IS NULL, t.due_at ASC, t.created_at DESC LIMIT 300"
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		var x Task
		var due sql.NullTime
		if err := rows.Scan(&x.ID, &x.Title, &x.Description, &x.EntityType, &x.EntityID, &x.AssigneeID,
			&x.Assignee, &due, &x.Priority, &x.Status, &x.CreatedAt, &x.UpdatedAt); err != nil {
			return nil, err
		}
		if due.Valid {
			t := due.Time
			x.DueAt = &t
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

type TaskInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	EntityType  string `json:"entity_type"`
	EntityID    string `json:"entity_id"`
	AssigneeID  string `json:"assignee_id"`
	DueAt       string `json:"due_at"`
	Priority    string `json:"priority"`
	Status      string `json:"status"`
}

func (s *Service) CreateTask(ctx context.Context, tenantID, userID string, in TaskInput) (*Task, error) {
	in.Title = strings.TrimSpace(in.Title)
	if len(in.Title) < 2 || len(in.Title) > 190 {
		return nil, apperr.InvalidField("title", "title must be 2-190 characters")
	}
	if in.Priority == "" {
		in.Priority = "normal"
	}
	if in.Priority != "low" && in.Priority != "normal" && in.Priority != "high" {
		return nil, apperr.InvalidField("priority", "priority must be low, normal or high")
	}
	if in.AssigneeID != "" {
		if err := s.ensureMember(ctx, tenantID, in.AssigneeID); err != nil {
			return nil, err
		}
	}
	var due any
	if in.DueAt != "" {
		t, err := parseWhen(in.DueAt)
		if err != nil {
			return nil, apperr.InvalidField("due_at", "use an RFC3339 timestamp")
		}
		due = t
	}
	id := ids.New()
	now := s.now().UTC()
	_, err := s.db.ExecContext(ctx, `INSERT INTO tasks
		(id, tenant_id, title, description, entity_type, entity_id, assignee_id, due_at, priority, status, created_by, created_at, updated_at)
		VALUES (?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,?,'open',NULLIF(?,''),?,?)`,
		id, tenantID, in.Title, truncate(in.Description, 500), truncate(in.EntityType, 40), in.EntityID,
		in.AssigneeID, due, in.Priority, userID, now, now)
	if err != nil {
		return nil, err
	}
	return s.taskByID(ctx, tenantID, id)
}

func (s *Service) UpdateTask(ctx context.Context, tenantID, id string, in TaskInput) (*Task, error) {
	current, err := s.taskByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Title) != "" {
		current.Title = strings.TrimSpace(in.Title)
	}
	if in.Description != "" {
		current.Description = in.Description
	}
	if in.Priority != "" && in.Priority != current.Priority {
		if in.Priority != "low" && in.Priority != "normal" && in.Priority != "high" {
			return nil, apperr.InvalidField("priority", "invalid priority")
		}
		current.Priority = in.Priority
	}
	if in.Status != "" {
		if in.Status != "open" && in.Status != "done" && in.Status != "canceled" {
			return nil, apperr.InvalidField("status", "status must be open, done or canceled")
		}
		current.Status = in.Status
	}
	if in.AssigneeID != "" {
		if err := s.ensureMember(ctx, tenantID, in.AssigneeID); err != nil {
			return nil, err
		}
		current.AssigneeID = in.AssigneeID
	}
	var due any
	if in.DueAt != "" {
		t, err := parseWhen(in.DueAt)
		if err != nil {
			return nil, apperr.InvalidField("due_at", "use an RFC3339 timestamp")
		}
		due = t
	} else if current.DueAt != nil {
		due = *current.DueAt
	}
	_, err = s.db.ExecContext(ctx, `UPDATE tasks SET title=?, description=?, priority=?, status=?,
		assignee_id=NULLIF(?,''), due_at=?, updated_at=? WHERE tenant_id=? AND id=?`,
		current.Title, truncate(current.Description, 500), current.Priority, current.Status,
		current.AssigneeID, due, s.now().UTC(), tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.taskByID(ctx, tenantID, id)
}

func (s *Service) DeleteTask(ctx context.Context, tenantID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tasks WHERE tenant_id=? AND id=?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("task")
	}
	return nil
}

func (s *Service) taskByID(ctx context.Context, tenantID, id string) (*Task, error) {
	var x Task
	var due sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT t.id, t.title, t.description, t.entity_type, COALESCE(t.entity_id,''),
		COALESCE(t.assignee_id,''), COALESCE(u.name,''), t.due_at, t.priority, t.status, t.created_at, t.updated_at
		FROM tasks t LEFT JOIN users u ON u.id=t.assignee_id WHERE t.tenant_id=? AND t.id=?`, tenantID, id).
		Scan(&x.ID, &x.Title, &x.Description, &x.EntityType, &x.EntityID, &x.AssigneeID, &x.Assignee,
			&due, &x.Priority, &x.Status, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("task")
	}
	if err != nil {
		return nil, err
	}
	if due.Valid {
		t := due.Time
		x.DueAt = &t
	}
	return &x, nil
}

// Summary powers the dashboard widget.
func (s *Service) Summary(ctx context.Context, tenantID string) (*Summary, error) {
	var out Summary
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM publish_schedules WHERE tenant_id=? AND status IN ('scheduled','queued')),
		(SELECT COUNT(*) FROM tasks WHERE tenant_id=? AND status='open'),
		(SELECT COUNT(*) FROM tasks WHERE tenant_id=? AND status='open' AND due_at IS NOT NULL AND due_at < UTC_TIMESTAMP(3)),
		(SELECT COUNT(*) FROM campaigns WHERE tenant_id=? AND status='active')`,
		tenantID, tenantID, tenantID, tenantID).
		Scan(&out.Scheduled, &out.OpenTasks, &out.OverdueTasks, &out.ActiveCampaign)
	return &out, err
}

// ---------------------------------------------------------------- helpers --

func (s *Service) ensureProduct(ctx context.Context, tenantID, productID string) error {
	if strings.TrimSpace(productID) == "" {
		return apperr.InvalidField("product_id", "product_id is required")
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, productID, tenantID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return apperr.NotFound("product")
	}
	return nil
}

func (s *Service) ensureStore(ctx context.Context, tenantID, storeID string) error {
	if strings.TrimSpace(storeID) == "" {
		return apperr.InvalidField("store_id", "store_id is required")
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM woocommerce_stores WHERE id=? AND tenant_id=?`, storeID, tenantID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return apperr.NotFound("store")
	}
	return nil
}

func (s *Service) ensureMember(ctx context.Context, tenantID, userID string) error {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id=? AND tenant_id=? AND status='active'`, userID, tenantID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return apperr.NotFound("member")
	}
	return nil
}

func parseWhen(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("empty")
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported time")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
