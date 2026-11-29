package billing

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
)

// InvoicePDF renders an invoice as a printable PDF. It deliberately uses core
// fonts only (no external font download) and therefore transliterates
// characters outside Latin-1 to keep output valid.
func (s *Service) InvoicePDF(ctx context.Context, tenantID, invoiceID string) ([]byte, error) {
	inv, err := s.Invoice(ctx, tenantID, invoiceID)
	if err != nil {
		return nil, err
	}
	var tenantName, tenantAddress, tenantTax string
	_ = s.db.QueryRowContext(ctx, `SELECT name, COALESCE(address,''), COALESCE(tax_id,'') FROM tenants WHERE id=?`, tenantID).
		Scan(&tenantName, &tenantAddress, &tenantTax)
	var email string
	_ = s.db.QueryRowContext(ctx, `SELECT email FROM users WHERE tenant_id=? AND role='owner' ORDER BY created_at LIMIT 1`, tenantID).Scan(&email)

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetTitle("Invoice "+inv.Number, true)
	pdf.SetAuthor("Universal Scraper", true)
	pdf.AddPage()
	pageW, _ := pdf.GetPageSize()
	right := pageW - 15

	pdf.SetFont("Helvetica", "B", 18)
	pdf.SetTextColor(30, 41, 59)
	pdf.CellFormat(0, 10, "INVOICE", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetTextColor(100, 116, 139)
	pdf.CellFormat(0, 5, "Universal Scraper · Commerce Management", "", 1, "L", false, 0, "")

	pdf.SetY(18)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.SetTextColor(30, 41, 59)
	pdf.SetX(right - 70)
	pdf.CellFormat(70, 6, latin(inv.Number), "", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetX(right - 70)
	pdf.CellFormat(70, 5, "Issued "+latin(inv.IssuedAt.UTC().Format("02 Jan 2006")), "", 1, "R", false, 0, "")
	pdf.SetX(right - 70)
	pdf.CellFormat(70, 5, "Status: "+strings.ToUpper(inv.Status), "", 1, "R", false, 0, "")
	if inv.PeriodStart != "" {
		pdf.SetX(right - 70)
		pdf.CellFormat(70, 5, latin(inv.PeriodStart+" → "+inv.PeriodEnd), "", 1, "R", false, 0, "")
	}

	pdf.SetY(45)
	pdf.SetFont("Helvetica", "B", 9)
	pdf.CellFormat(90, 5, "BILL TO", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetTextColor(30, 41, 59)
	pdf.CellFormat(90, 5, latin(tenantName), "", 1, "L", false, 0, "")
	if tenantAddress != "" {
		for _, line := range strings.Split(tenantAddress, "\n") {
			pdf.CellFormat(90, 5, latin(line), "", 1, "L", false, 0, "")
		}
	}
	if tenantTax != "" {
		pdf.CellFormat(90, 5, "Tax ID: "+latin(tenantTax), "", 1, "L", false, 0, "")
	}
	if email != "" {
		pdf.CellFormat(90, 5, latin(email), "", 1, "L", false, 0, "")
	}

	pdf.Ln(6)
	pdf.SetFillColor(241, 245, 249)
	pdf.SetTextColor(71, 85, 105)
	pdf.SetFont("Helvetica", "B", 8.5)
	pdf.CellFormat(105, 8, " DESCRIPTION", "B", 0, "L", true, 0, "")
	pdf.CellFormat(20, 8, "QTY", "B", 0, "R", true, 0, "")
	pdf.CellFormat(30, 8, "UNIT", "B", 0, "R", true, 0, "")
	pdf.CellFormat(30, 8, "AMOUNT", "B", 1, "R", true, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetTextColor(30, 41, 59)
	for _, item := range inv.Items {
		pdf.CellFormat(105, 7, " "+latin(truncateText(item.Description, 70)), "B", 0, "L", false, 0, "")
		pdf.CellFormat(20, 7, fmt.Sprintf("%d", item.Quantity), "B", 0, "R", false, 0, "")
		pdf.CellFormat(30, 7, latin(money(item.UnitPrice, inv.Currency)), "B", 0, "R", false, 0, "")
		pdf.CellFormat(30, 7, latin(money(item.Amount, inv.Currency)), "B", 1, "R", false, 0, "")
	}
	pdf.Ln(4)
	totalRow := func(label, value string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		pdf.SetFont("Helvetica", style, 9.5)
		pdf.SetX(right - 70)
		pdf.CellFormat(35, 6, label, "", 0, "R", false, 0, "")
		pdf.CellFormat(35, 6, latin(value), "", 1, "R", false, 0, "")
	}
	totalRow("Subtotal", money(inv.Subtotal, inv.Currency), false)
	if inv.Tax > 0 {
		totalRow("Tax", money(inv.Tax, inv.Currency), false)
	}
	totalRow("Total", money(inv.Total, inv.Currency), true)

	pdf.Ln(10)
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(100, 116, 139)
	pdf.MultiCell(0, 4.5, latin("This invoice was generated from the Universal Scraper billing ledger. "+
		"Paid status is recorded only after a signature-verified payment webhook or an audited manual verification."), "", "L", false)
	if inv.PaidAt != nil {
		pdf.CellFormat(0, 5, latin("Paid at "+inv.PaidAt.UTC().Format("02 Jan 2006 15:04 UTC")), "", 1, "L", false, 0, "")
	}
	pdf.Ln(2)
	pdf.CellFormat(0, 5, latin("Invoice ID: "+inv.ID), "", 1, "L", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func latin(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' {
			b.WriteRune(r)
			continue
		}
		if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else if r >= 160 && r <= 255 {
			b.WriteRune(r)
		} else {
			switch r {
			case '—', '–':
				b.WriteByte('-')
			case '’', '‘':
				b.WriteByte('\'')
			case '“', '”':
				b.WriteByte('"')
			case '→':
				b.WriteString("->")
			case '·':
				b.WriteByte('-')
			default:
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func money(v float64, currency string) string {
	return fmt.Sprintf("%s %.2f", currency, v)
}
