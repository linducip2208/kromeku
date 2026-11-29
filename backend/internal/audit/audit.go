// Package audit writes and reads the immutable tenant audit trail.
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
	"universalscraper/internal/observability"
)

// Write records an audit event. It is intentionally best-effort: an audit
// failure must not fail the business operation, but it is logged.
func Write(ctx context.Context, db *sql.DB, r *http.Request, action, entityType, entityID string, meta map[string]any) {
	p, ok := identity.From(ctx)
	if !ok {
		return
	}
	actorType := p.ActorType
	if actorType == "" {
		actorType = "user"
	}
	var userID any
	if p.UserID != "" {
		userID = p.UserID
	}
	var metaJSON []byte
	if len(meta) > 0 {
		metaJSON, _ = json.Marshal(meta)
	}
	ip, ua := "", ""
	if r != nil {
		ip = clientIP(r)
		ua = truncate(r.UserAgent(), 255)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO audit_logs
		(id, tenant_id, user_id, actor_type, action, entity_type, entity_id, ip, user_agent, meta, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))`,
		ids.New(), p.TenantID, userID, actorType, action, entityType, entityID, ip, ua, nullableJSON(metaJSON))
	if err != nil {
		observability.Logger(ctx).Warn("audit write failed", "action", action, "error", err)
	}
}

// WriteAs records an audit event for a known tenant/user without relying on a
// request-scoped principal (registration, webhooks, worker processes).
func WriteAs(ctx context.Context, db *sql.DB, tenantID, userID, actorType, action, entityType, entityID string, meta map[string]any, r *http.Request) {
	var user any
	if userID != "" {
		user = userID
	}
	var metaJSON []byte
	if len(meta) > 0 {
		metaJSON, _ = json.Marshal(meta)
	}
	ip, ua := "", ""
	if r != nil {
		ip = clientIP(r)
		ua = truncate(r.UserAgent(), 255)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO audit_logs
		(id, tenant_id, user_id, actor_type, action, entity_type, entity_id, ip, user_agent, meta, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, user, actorType, action, entityType, entityID, ip, ua, nullableJSON(metaJSON))
	if err != nil {
		observability.Logger(ctx).Warn("audit write failed", "action", action, "error", err)
	}
}

type Entry struct {
	ID         string          `json:"id"`
	UserID     *string         `json:"user_id,omitempty"`
	ActorType  string          `json:"actor_type"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"user_agent,omitempty"`
	Meta       json.RawMessage `json:"meta,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

func List(ctx context.Context, db *sql.DB, tenantID, entityType, action string, limit, offset int) ([]Entry, int, error) {
	where := "tenant_id = ?"
	args := []any{tenantID}
	if entityType != "" {
		where += " AND entity_type = ?"
		args = append(args, entityType)
	}
	if action != "" {
		where += " AND action = ?"
		args = append(args, action)
	}
	var total int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := db.QueryContext(ctx, `SELECT id, user_id, actor_type, action, entity_type, entity_id, ip, user_agent, meta, created_at
		FROM audit_logs WHERE `+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var userID sql.NullString
		var meta []byte
		if err := rows.Scan(&e.ID, &userID, &e.ActorType, &e.Action, &e.EntityType, &e.EntityID, &e.IP, &e.UserAgent, &meta, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		if userID.Valid {
			e.UserID = &userID.String
		}
		if len(meta) > 0 {
			e.Meta = json.RawMessage(meta)
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func nullableJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	for i := len(host) - 1; i >= 0; i-- {
		if host[i] == ':' {
			return host[:i]
		}
	}
	return host
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
