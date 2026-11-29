package billing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"universalscraper/internal/mail"
)

// billingRecipients returns the people who should receive invoice mail:
// active owners first, then admins. Duplicates are removed.
func (s *Service) billingRecipients(ctx context.Context, tenantID string) []string {
	rows, err := s.db.QueryContext(ctx, `SELECT email FROM users
		WHERE tenant_id=? AND status='active' AND role IN ('owner','admin')
		ORDER BY FIELD(role,'owner','admin'), created_at LIMIT 5`, tenantID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	seen := map[string]bool{}
	out := make([]string, 0, 2)
	for rows.Next() {
		var email string
		if rows.Scan(&email) != nil {
			continue
		}
		email = strings.TrimSpace(email)
		if email == "" || seen[email] {
			continue
		}
		seen[email] = true
		out = append(out, email)
	}
	return out
}

// sendBillingEmail is best-effort: SMTP problems never roll back a payment or
// an invoice. Errors are logged and the request continues.
func (s *Service) sendBillingEmail(ctx context.Context, tenantID, subject, body string) {
	if s.mailer == nil {
		return
	}
	recipients := s.billingRecipients(ctx, tenantID)
	if len(recipients) == 0 {
		return
	}
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	for _, to := range recipients {
		if err := s.mailer.Send(sendCtx, mail.Message{To: to, Subject: subject, Body: body}); err != nil {
			s.log.Warn("billing email failed", "tenant", tenantID, "to", to, "error", err)
		}
	}
}

func (s *Service) billingLink() string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + "/billing"
}

func moneyText(amount float64, currency string) string {
	return fmt.Sprintf("%s %.2f", currency, amount)
}
