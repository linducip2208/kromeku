// Package queue implements a MySQL-backed job queue with exponential backoff,
// dead-letter handling, per-tenant concurrency limits and graceful shutdown.
package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
)

type Job struct {
	ID             string          `json:"id"`
	TenantID       string          `json:"tenant_id"`
	SessionID      *string         `json:"session_id,omitempty"`
	Queue          string          `json:"queue"`
	Type           string          `json:"type"`
	Status         string          `json:"status"`
	Payload        json.RawMessage `json:"payload"`
	Result         json.RawMessage `json:"result,omitempty"`
	Priority       int             `json:"priority"`
	Attempts       int             `json:"attempts"`
	MaxAttempts    int             `json:"max_attempts"`
	RunAt          time.Time       `json:"run_at"`
	DeadlineAt     *time.Time      `json:"deadline_at,omitempty"`
	LockedBy       *string         `json:"locked_by,omitempty"`
	LockedAt       *time.Time      `json:"locked_at,omitempty"`
	LastError      *string         `json:"last_error,omitempty"`
	IdempotencyKey *string         `json:"idempotency_key,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
}

type EnqueueInput struct {
	TenantID       string
	SessionID      string
	Queue          string
	Type           string
	Payload        any
	Priority       int
	MaxAttempts    int
	RunAt          time.Time
	Deadline       time.Duration
	IdempotencyKey string
}

type Queue struct {
	db *sql.DB
}

func New(db *sql.DB) *Queue { return &Queue{db: db} }

const jobCols = `id, tenant_id, session_id, queue, type, status, payload, result, priority, attempts,
	max_attempts, run_at, deadline_at, locked_by, locked_at, last_error, idempotency_key,
	created_at, updated_at, finished_at`

func scanJob(s interface{ Scan(...any) error }) (*Job, error) {
	var j Job
	var session, lockedBy, lastErr, idem sql.NullString
	var result []byte
	var deadline, lockedAt, finished sql.NullTime
	err := s.Scan(&j.ID, &j.TenantID, &session, &j.Queue, &j.Type, &j.Status, &j.Payload, &result,
		&j.Priority, &j.Attempts, &j.MaxAttempts, &j.RunAt, &deadline, &lockedBy, &lockedAt,
		&lastErr, &idem, &j.CreatedAt, &j.UpdatedAt, &finished)
	if err != nil {
		return nil, err
	}
	if session.Valid {
		j.SessionID = &session.String
	}
	if len(result) > 0 {
		j.Result = json.RawMessage(result)
	}
	if deadline.Valid {
		j.DeadlineAt = &deadline.Time
	}
	if lockedBy.Valid {
		j.LockedBy = &lockedBy.String
	}
	if lockedAt.Valid {
		j.LockedAt = &lockedAt.Time
	}
	if lastErr.Valid {
		j.LastError = &lastErr.String
	}
	if idem.Valid {
		j.IdempotencyKey = &idem.String
	}
	if finished.Valid {
		j.FinishedAt = &finished.Time
	}
	return &j, nil
}

// Enqueue inserts a job. When the idempotency key already exists for the same
// tenant and type, the existing job is returned instead of creating a second.
func (q *Queue) Enqueue(ctx context.Context, in EnqueueInput) (*Job, bool, error) {
	if in.Type == "" {
		return nil, false, errors.New("job type is required")
	}
	if in.Queue == "" {
		in.Queue = "default"
	}
	if in.MaxAttempts <= 0 {
		in.MaxAttempts = 5
	}
	if in.RunAt.IsZero() {
		in.RunAt = time.Now().UTC()
	}
	if in.IdempotencyKey != "" {
		if existing, err := q.findByIdempotency(ctx, in.TenantID, in.Type, in.IdempotencyKey); err == nil {
			return existing, false, nil
		}
	}
	id := ids.New()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	created, err := q.EnqueueTx(ctx, tx, in, id)
	if err != nil {
		_ = tx.Rollback()
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") && in.IdempotencyKey != "" {
			if existing, e := q.findByIdempotency(ctx, in.TenantID, in.Type, in.IdempotencyKey); e == nil {
				return existing, false, nil
			}
		}
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	job, err := q.getByID(ctx, id)
	return job, created, err
}

// EnqueueTx inserts a job inside a caller transaction. The caller supplies the
// id so related records can reference it before commit.
func (q *Queue) EnqueueTx(ctx context.Context, tx *sql.Tx, in EnqueueInput, id string) (bool, error) {
	if in.Type == "" {
		return false, errors.New("job type is required")
	}
	if in.Queue == "" {
		in.Queue = "default"
	}
	if in.MaxAttempts <= 0 {
		in.MaxAttempts = 5
	}
	if in.RunAt.IsZero() {
		in.RunAt = time.Now().UTC()
	}
	payload, err := json.Marshal(in.Payload)
	if err != nil {
		return false, fmt.Errorf("marshal job payload: %w", err)
	}
	var deadline any
	if in.Deadline > 0 {
		deadline = time.Now().UTC().Add(in.Deadline)
	}
	var session any
	if in.SessionID != "" {
		session = in.SessionID
	}
	var idem any
	if in.IdempotencyKey != "" {
		idem = in.IdempotencyKey
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO jobs
		(id, tenant_id, session_id, queue, type, status, payload, priority, attempts, max_attempts,
		 run_at, deadline_at, idempotency_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'queued', ?, ?, 0, ?, ?, ?, ?, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3))`,
		id, in.TenantID, session, in.Queue, in.Type, string(payload), in.Priority, in.MaxAttempts,
		in.RunAt, deadline, idem)
	if err != nil {
		return false, err
	}
	return true, nil
}

func (q *Queue) findByIdempotency(ctx context.Context, tenantID, typ, key string) (*Job, error) {
	row := q.db.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE tenant_id=? AND type=? AND idempotency_key=?`, tenantID, typ, key)
	return scanJob(row)
}

func (q *Queue) Get(ctx context.Context, tenantID, id string) (*Job, error) {
	row := q.db.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE tenant_id=? AND id=?`, tenantID, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	return j, err
}

// Claim atomically locks the next eligible job. The per-tenant running-job
// cap is enforced in SQL so multiple workers cannot exceed it.
func (q *Queue) Claim(ctx context.Context, workerID string, queues []string, tenantConcurrency int) (*Job, error) {
	if len(queues) == 0 {
		queues = []string{"default"}
	}
	if tenantConcurrency <= 0 {
		tenantConcurrency = 4
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(queues)), ",")
	args := make([]any, 0, len(queues)+3)
	for _, qu := range queues {
		args = append(args, qu)
	}
	args = append(args, tenantConcurrency)

	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var id string
	query := `SELECT j.id FROM jobs j
		WHERE j.status='queued' AND j.run_at <= UTC_TIMESTAMP(3) AND j.queue IN (` + placeholders + `)
		  AND (SELECT COUNT(*) FROM jobs r WHERE r.tenant_id=j.tenant_id AND r.status='running') < ?
		ORDER BY j.priority DESC, j.run_at ASC, j.id ASC
		LIMIT 1 FOR UPDATE SKIP LOCKED`
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE jobs SET status='running', attempts=attempts+1,
		locked_by=?, locked_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3)
		WHERE id=? AND status='queued'`, workerID, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return q.getByID(ctx, id)
}

func (q *Queue) getByID(ctx context.Context, id string) (*Job, error) {
	row := q.db.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id=?`, id)
	return scanJob(row)
}

func (q *Queue) Complete(ctx context.Context, jobID string, result any) error {
	var raw any
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	_, err := q.db.ExecContext(ctx, `UPDATE jobs SET status='succeeded', result=?, finished_at=UTC_TIMESTAMP(3),
		updated_at=UTC_TIMESTAMP(3), locked_by=NULL, locked_at=NULL WHERE id=? AND status='running'`, raw, jobID)
	return err
}

// Fail schedules a retry with exponential backoff, or moves the job to the
// dead-letter state once attempts are exhausted.
func (q *Queue) Fail(ctx context.Context, job *Job, cause error) (string, time.Time) {
	msg := ""
	if cause != nil {
		msg = truncate(cause.Error(), 2000)
	}
	now := time.Now().UTC()
	if job.Attempts >= job.MaxAttempts {
		_, _ = q.db.ExecContext(ctx, `UPDATE jobs SET status='dead', last_error=?, finished_at=UTC_TIMESTAMP(3),
			updated_at=UTC_TIMESTAMP(3), locked_by=NULL, locked_at=NULL WHERE id=?`, msg, job.ID)
		return "dead", now
	}
	delay := backoff(job.Attempts)
	retryAt := now.Add(delay)
	_, _ = q.db.ExecContext(ctx, `UPDATE jobs SET status='queued', last_error=?, run_at=?, updated_at=UTC_TIMESTAMP(3),
		locked_by=NULL, locked_at=NULL WHERE id=?`, msg, retryAt, job.ID)
	return "queued", retryAt
}

func backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	seconds := math.Pow(2, float64(attempts)) // 2s, 4s, 8s ...
	if seconds > 3600 {
		seconds = 3600
	}
	jitter := rand.Float64() * 0.25 * seconds // #nosec G404 -- retry jitter only, not a security decision
	return time.Duration((seconds + jitter) * float64(time.Second))
}

// Cancel stops a queued or running job. Running workers observe the status
// change on completion and discard their result.
func (q *Queue) Cancel(ctx context.Context, tenantID, id string) error {
	res, err := q.db.ExecContext(ctx, `UPDATE jobs SET status='canceled', finished_at=UTC_TIMESTAMP(3),
		updated_at=UTC_TIMESTAMP(3), locked_by=NULL, locked_at=NULL
		WHERE id=? AND tenant_id=? AND status IN ('queued','running','failed')`, id, tenantID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New(409, "job_not_cancelable", "Job cannot be canceled in its current state")
	}
	return nil
}

// Retry manually requeues a dead or failed job.
func (q *Queue) Retry(ctx context.Context, tenantID, id string) error {
	res, err := q.db.ExecContext(ctx, `UPDATE jobs SET status='queued', attempts=0, run_at=UTC_TIMESTAMP(3),
		last_error=NULL, finished_at=NULL, updated_at=UTC_TIMESTAMP(3)
		WHERE id=? AND tenant_id=? AND status IN ('dead','failed','canceled')`, id, tenantID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New(409, "job_not_retryable", "Only failed, dead or canceled jobs can be retried")
	}
	return nil
}

// Release returns a claimed job to the queue without consuming an attempt.
// It is used when a tenant concurrency cap or paused session defers the job.
func (q *Queue) Release(ctx context.Context, jobID string, delay time.Duration) {
	if delay <= 0 {
		delay = 5 * time.Second
	}
	_, _ = q.db.ExecContext(ctx, `UPDATE jobs SET status='queued',
		attempts=IF(attempts>0, attempts-1, 0), run_at=DATE_ADD(UTC_TIMESTAMP(3), INTERVAL ? SECOND),
		locked_by=NULL, locked_at=NULL, updated_at=UTC_TIMESTAMP(3) WHERE id=? AND status='running'`,
		int(delay.Seconds()), jobID)
}

// MarkCanceled finalizes a running job as canceled.
func (q *Queue) MarkCanceled(ctx context.Context, jobID string) {
	_, _ = q.db.ExecContext(ctx, `UPDATE jobs SET status='canceled', finished_at=UTC_TIMESTAMP(3),
		updated_at=UTC_TIMESTAMP(3), locked_by=NULL, locked_at=NULL WHERE id=? AND status='running'`, jobID)
}

// RecoverStale resets jobs whose worker disappeared.
func (q *Queue) RecoverStale(ctx context.Context, olderThan time.Duration) (int64, error) {
	res, err := q.db.ExecContext(ctx, `UPDATE jobs SET status = IF(attempts >= max_attempts, 'dead', 'queued'),
		locked_by=NULL, locked_at=NULL, last_error='worker lock expired', updated_at=UTC_TIMESTAMP(3)
		WHERE status='running' AND locked_at < DATE_SUB(UTC_TIMESTAMP(3), INTERVAL ? SECOND)`,
		int(olderThan.Seconds()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type Stats struct {
	Queued              int   `json:"queued"`
	Running             int   `json:"running"`
	Succeeded           int   `json:"succeeded"`
	Failed              int   `json:"failed"`
	Dead                int   `json:"dead"`
	Canceled            int   `json:"canceled"`
	OldestQueuedSeconds int64 `json:"oldest_queued_seconds"`
}

func (q *Queue) Stats(ctx context.Context, tenantID string) (*Stats, error) {
	query := `SELECT
		SUM(status='queued'), SUM(status='running'), SUM(status='succeeded'),
		SUM(status='failed'), SUM(status='dead'), SUM(status='canceled') FROM jobs`
	args := []any{}
	if tenantID != "" {
		query += ` WHERE tenant_id=?`
		args = append(args, tenantID)
	}
	var s Stats
	var a, b, c, d, e, f sql.NullInt64
	if err := q.db.QueryRowContext(ctx, query, args...).Scan(&a, &b, &c, &d, &e, &f); err != nil {
		return nil, err
	}
	s.Queued, s.Running, s.Succeeded = int(a.Int64), int(b.Int64), int(c.Int64)
	s.Failed, s.Dead, s.Canceled = int(d.Int64), int(e.Int64), int(f.Int64)
	oldest := `SELECT UNIX_TIMESTAMP(UTC_TIMESTAMP(3)) - UNIX_TIMESTAMP(MIN(run_at)) FROM jobs WHERE status='queued'`
	oargs := []any{}
	if tenantID != "" {
		oldest += ` AND tenant_id=?`
		oargs = append(oargs, tenantID)
	}
	var secs sql.NullInt64
	_ = q.db.QueryRowContext(ctx, oldest, oargs...).Scan(&secs)
	s.OldestQueuedSeconds = secs.Int64
	return &s, nil
}

// List returns jobs for a tenant with optional filters.
func (q *Queue) List(ctx context.Context, tenantID string, types []string, status string, sessionID string, limit, offset int) ([]Job, int, error) {
	where := []string{"tenant_id=?"}
	args := []any{tenantID}
	if status != "" {
		where = append(where, "status=?")
		args = append(args, status)
	}
	if sessionID != "" {
		where = append(where, "session_id=?")
		args = append(args, sessionID)
	}
	if len(types) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(types)), ",")
		where = append(where, "type IN ("+ph+")")
		for _, t := range types {
			args = append(args, t)
		}
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := q.db.QueryContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE `+cond+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, args...) // #nosec G202 -- cond is built from fixed fragments; values are bound
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *j)
	}
	return out, total, rows.Err()
}

// Purge removes finished jobs older than the retention window.
func (q *Queue) Purge(ctx context.Context, olderThan time.Duration) (int64, error) {
	res, err := q.db.ExecContext(ctx, `DELETE FROM jobs WHERE status IN ('succeeded','canceled')
		AND finished_at < DATE_SUB(UTC_TIMESTAMP(3), INTERVAL ? SECOND)`, int(olderThan.Seconds()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
