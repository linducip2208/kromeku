package extraction

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"universalscraper/internal/connectors"
	"universalscraper/internal/extract"
	"universalscraper/internal/ids"
)

type AdapterHealth struct {
	Connector     string     `json:"connector"`
	Host          string     `json:"host"`
	Successes     int64      `json:"successes"`
	Failures      int64      `json:"failures"`
	SuccessRate   float64    `json:"success_rate"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastFailureAt *time.Time `json:"last_failure_at,omitempty"`
	LastErrorCode string     `json:"last_error_code,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// ErrorCode classifies an extraction failure without exposing page content.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "anti-bot") || strings.Contains(msg, "captcha") || strings.Contains(msg, "challenge"):
		return "challenge"
	case strings.Contains(msg, "rate limit") || strings.Contains(msg, "429") || strings.Contains(msg, "too many requests"):
		return "rate_limited"
	case errors.Is(err, connectors.ErrSiteRequiresBrowser) || strings.Contains(msg, "requires_browser"):
		return "requires_browser"
	case errors.Is(err, extract.ErrNoProductData) || strings.Contains(msg, "no product data") || strings.Contains(msg, "no_product_data"):
		return "no_product_data"
	case strings.Contains(msg, "fetch_failed") || strings.Contains(msg, "could not fetch"):
		return "fetch_failed"
	case strings.Contains(msg, "upstream_error"):
		return "upstream_error"
	case strings.Contains(msg, "unsupported_content"):
		return "unsupported_content"
	case strings.Contains(msg, "unsupported_site"):
		return "unsupported_site"
	default:
		return "extraction_failed"
	}
}

func (s *Service) recordAdapterHealth(ctx context.Context, tenantID, connector, host string, cause error) {
	connector = truncateHealth(connector, 40)
	host = truncateHealth(host, 190)
	if connector == "" || host == "" {
		return
	}
	if cause == nil {
		_, _ = s.db.ExecContext(ctx, `INSERT INTO adapter_health
			(id, tenant_id, connector, host, successes, failures, last_success_at, updated_at)
			VALUES (?,?,?,?,1,0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
			ON DUPLICATE KEY UPDATE successes=successes+1, last_success_at=UTC_TIMESTAMP(3),
			last_error_code=NULL, last_error=NULL, updated_at=UTC_TIMESTAMP(3)`,
			ids.New(), tenantID, connector, host)
		return
	}
	code := ErrorCode(cause)
	message := truncateHealth(cause.Error(), 500)
	_, _ = s.db.ExecContext(ctx, `INSERT INTO adapter_health
		(id, tenant_id, connector, host, successes, failures, last_failure_at, last_error_code, last_error, updated_at)
		VALUES (?,?,?,?,0,1,UTC_TIMESTAMP(3),?,?,UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE failures=failures+1, last_failure_at=UTC_TIMESTAMP(3),
		last_error_code=VALUES(last_error_code), last_error=VALUES(last_error), updated_at=UTC_TIMESTAMP(3)`,
		ids.New(), tenantID, connector, host, code, message)
}

func (s *Service) AdapterHealth(ctx context.Context, tenantID string) ([]AdapterHealth, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT connector, host, successes, failures,
		last_success_at, last_failure_at, COALESCE(last_error_code,''), COALESCE(last_error,''), updated_at
		FROM adapter_health WHERE tenant_id=? ORDER BY updated_at DESC LIMIT 200`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdapterHealth{}
	for rows.Next() {
		var h AdapterHealth
		var success, failure sql.NullTime
		if err := rows.Scan(&h.Connector, &h.Host, &h.Successes, &h.Failures,
			&success, &failure, &h.LastErrorCode, &h.LastError, &h.UpdatedAt); err != nil {
			return nil, err
		}
		if success.Valid {
			t := success.Time
			h.LastSuccessAt = &t
		}
		if failure.Valid {
			t := failure.Time
			h.LastFailureAt = &t
		}
		total := h.Successes + h.Failures
		if total > 0 {
			h.SuccessRate = float64(h.Successes) / float64(total) * 100
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func truncateHealth(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}
