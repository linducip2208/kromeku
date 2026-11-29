// Package payments implements pluggable payment gateways. Gateways are enabled
// only when their credentials are configured; no secret is compiled in.
package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	ErrDisabled         = errors.New("payment provider is not configured")
	ErrInvalidSignature = errors.New("invalid webhook signature")
	ErrUnsupported      = errors.New("operation not supported by provider")
)

type CheckoutRequest struct {
	InvoiceID     string  `json:"invoice_id"`
	InvoiceNumber string  `json:"invoice_number"`
	Amount        float64 `json:"amount"`
	Currency      string  `json:"currency"`
	Description   string  `json:"description"`
	CustomerName  string  `json:"customer_name"`
	CustomerEmail string  `json:"customer_email"`
	ReturnURL     string  `json:"return_url"`
}

type CheckoutResult struct {
	Provider     string            `json:"provider"`
	ProviderRef  string            `json:"provider_ref"`
	Status       string            `json:"status"`
	RedirectURL  string            `json:"redirect_url,omitempty"`
	Token        string            `json:"token,omitempty"`
	Instructions map[string]string `json:"instructions,omitempty"`
}

type Event struct {
	Provider      string  `json:"provider"`
	EventID       string  `json:"event_id"`
	InvoiceNumber string  `json:"invoice_number"`
	ProviderRef   string  `json:"provider_ref"`
	Status        string  `json:"status"` // pending | succeeded | failed | refunded
	Method        string  `json:"method"`
	Amount        float64 `json:"amount"`
	Currency      string  `json:"currency"`
	Raw           []byte  `json:"-"`
}

type Provider interface {
	Name() string
	Enabled() bool
	CreateCheckout(ctx context.Context, req CheckoutRequest) (*CheckoutResult, error)
	VerifyWebhook(ctx context.Context, header http.Header, body []byte) (*Event, error)
}

func BuildProviders(cfg map[string]string) map[string]Provider {
	out := map[string]Provider{
		"manual": &manualProvider{},
	}
	if cfg["midtrans_server_key"] != "" {
		prod := strings.EqualFold(cfg["midtrans_is_production"], "true")
		base := "https://api.sandbox.midtrans.com"
		if prod {
			base = "https://api.midtrans.com"
		}
		out["midtrans"] = &midtransProvider{
			serverKey: cfg["midtrans_server_key"],
			clientKey: cfg["midtrans_client_key"],
			baseURL:   base,
			prod:      prod,
			client:    &http.Client{Timeout: 20 * time.Second},
		}
	}
	if cfg["xendit_callback_token"] != "" {
		out["xendit"] = &xenditProvider{
			apiKey:        cfg["xendit_api_key"],
			callbackToken: cfg["xendit_callback_token"],
			baseURL:       "https://api.xendit.co",
			client:        &http.Client{Timeout: 20 * time.Second},
		}
	}
	if cfg["hmac_webhook_secret"] != "" {
		out["hmac"] = &hmacProvider{secret: []byte(cfg["hmac_webhook_secret"])}
	}
	return out
}

// ---------------------------------------------------------------- manual ----

type manualProvider struct{}

func (m *manualProvider) Name() string  { return "manual" }
func (m *manualProvider) Enabled() bool { return true }

func (m *manualProvider) CreateCheckout(ctx context.Context, req CheckoutRequest) (*CheckoutResult, error) {
	return &CheckoutResult{
		Provider:    "manual",
		ProviderRef: req.InvoiceNumber,
		Status:      "pending",
		Instructions: map[string]string{
			"method":  "bank_transfer",
			"message": "Transfer the invoice total and include the invoice number as the transfer reference. Activation occurs after payment verification.",
			"invoice": req.InvoiceNumber,
		},
	}, nil
}

func (m *manualProvider) VerifyWebhook(ctx context.Context, header http.Header, body []byte) (*Event, error) {
	return nil, ErrUnsupported
}

// -------------------------------------------------------------- midtrans ----

type midtransProvider struct {
	serverKey string
	clientKey string
	baseURL   string
	prod      bool
	client    *http.Client
}

func (p *midtransProvider) Name() string  { return "midtrans" }
func (p *midtransProvider) Enabled() bool { return p.serverKey != "" }

func (p *midtransProvider) CreateCheckout(ctx context.Context, req CheckoutRequest) (*CheckoutResult, error) {
	payload := map[string]any{
		"transaction_details": map[string]any{
			"order_id":     req.InvoiceNumber,
			"gross_amount": int64(req.Amount + 0.5),
		},
		"customer_details": map[string]any{
			"first_name": req.CustomerName,
			"email":      req.CustomerEmail,
		},
		"callbacks":   map[string]any{"finish": req.ReturnURL},
		"credit_card": map[string]any{"secure": true},
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/snap/v1/transactions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.SetBasicAuth(p.serverKey, "")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("midtrans request: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("midtrans rejected checkout (%d): %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var out struct {
		Token       string `json:"token"`
		RedirectURL string `json:"redirect_url"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("midtrans response: %w", err)
	}
	return &CheckoutResult{Provider: "midtrans", ProviderRef: req.InvoiceNumber, Status: "pending",
		RedirectURL: out.RedirectURL, Token: out.Token}, nil
}

func (p *midtransProvider) VerifyWebhook(ctx context.Context, header http.Header, body []byte) (*Event, error) {
	var n struct {
		OrderID           string `json:"order_id"`
		StatusCode        string `json:"status_code"`
		GrossAmount       string `json:"gross_amount"`
		SignatureKey      string `json:"signature_key"`
		TransactionStatus string `json:"transaction_status"`
		FraudStatus       string `json:"fraud_status"`
		TransactionID     string `json:"transaction_id"`
		PaymentType       string `json:"payment_type"`
		Currency          string `json:"currency"`
	}
	if err := json.Unmarshal(body, &n); err != nil {
		return nil, fmt.Errorf("midtrans payload: %w", err)
	}
	if n.OrderID == "" || n.SignatureKey == "" {
		return nil, ErrInvalidSignature
	}
	sum := sha512.Sum512([]byte(n.OrderID + n.StatusCode + n.GrossAmount + p.serverKey))
	expected := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(n.SignatureKey)), []byte(expected)) != 1 {
		return nil, ErrInvalidSignature
	}
	amount, err := strconv.ParseFloat(strings.ReplaceAll(n.GrossAmount, ",", "."), 64)
	if err != nil {
		return nil, fmt.Errorf("midtrans amount: %w", err)
	}
	status := "pending"
	switch n.TransactionStatus {
	case "capture":
		if n.FraudStatus == "accept" {
			status = "succeeded"
		}
	case "settlement":
		status = "succeeded"
	case "pending":
		status = "pending"
	case "deny", "cancel", "expire", "failure":
		status = "failed"
	case "refund", "partial_refund":
		status = "refunded"
	}
	cur := n.Currency
	if cur == "" {
		cur = "IDR"
	}
	return &Event{
		Provider: "midtrans", EventID: "midtrans:" + n.TransactionID + ":" + n.TransactionStatus,
		InvoiceNumber: n.OrderID, ProviderRef: n.TransactionID, Status: status,
		Method: n.PaymentType, Amount: amount, Currency: cur, Raw: body,
	}, nil
}

// ---------------------------------------------------------------- xendit ----

type xenditProvider struct {
	apiKey        string
	callbackToken string
	baseURL       string
	client        *http.Client
}

func (p *xenditProvider) Name() string  { return "xendit" }
func (p *xenditProvider) Enabled() bool { return p.callbackToken != "" }

func (p *xenditProvider) CreateCheckout(ctx context.Context, req CheckoutRequest) (*CheckoutResult, error) {
	if p.apiKey == "" {
		return nil, ErrDisabled
	}
	payload := map[string]any{
		"external_id":          req.InvoiceNumber,
		"amount":               int64(req.Amount + 0.5),
		"description":          req.Description,
		"invoice_duration":     86400,
		"currency":             req.Currency,
		"customer":             map[string]any{"given_names": req.CustomerName, "email": req.CustomerEmail},
		"success_redirect_url": req.ReturnURL,
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/v2/invoices", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.SetBasicAuth(p.apiKey, "")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("xendit request: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xendit rejected checkout (%d): %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var out struct {
		ID         string `json:"id"`
		InvoiceURL string `json:"invoice_url"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("xendit response: %w", err)
	}
	return &CheckoutResult{Provider: "xendit", ProviderRef: out.ID, Status: "pending", RedirectURL: out.InvoiceURL}, nil
}

func (p *xenditProvider) VerifyWebhook(ctx context.Context, header http.Header, body []byte) (*Event, error) {
	token := header.Get("X-Callback-Token")
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(p.callbackToken)) != 1 {
		return nil, ErrInvalidSignature
	}
	var n struct {
		ID            string  `json:"id"`
		ExternalID    string  `json:"external_id"`
		Status        string  `json:"status"`
		PaidAmount    float64 `json:"paid_amount"`
		PaymentMethod string  `json:"payment_method"`
		Currency      string  `json:"currency"`
	}
	if err := json.Unmarshal(body, &n); err != nil {
		return nil, fmt.Errorf("xendit payload: %w", err)
	}
	status := "pending"
	switch strings.ToUpper(n.Status) {
	case "PAID", "SETTLED":
		status = "succeeded"
	case "EXPIRED", "FAILED":
		status = "failed"
	case "REFUNDED":
		status = "refunded"
	}
	cur := n.Currency
	if cur == "" {
		cur = "IDR"
	}
	return &Event{Provider: "xendit", EventID: "xendit:" + n.ID + ":" + n.Status, InvoiceNumber: n.ExternalID,
		ProviderRef: n.ID, Status: status, Method: n.PaymentMethod, Amount: n.PaidAmount, Currency: cur, Raw: body}, nil
}

// ------------------------------------------------------------------ hmac ----

// hmacProvider verifies `X-Signature: t=<unix>,v1=<hex hmac-sha256(body)>` with a
// five minute replay window. It lets any gateway be bridged without code.
type hmacProvider struct{ secret []byte }

func (p *hmacProvider) Name() string  { return "hmac" }
func (p *hmacProvider) Enabled() bool { return len(p.secret) > 0 }

func (p *hmacProvider) CreateCheckout(ctx context.Context, req CheckoutRequest) (*CheckoutResult, error) {
	return &CheckoutResult{Provider: "hmac", ProviderRef: req.InvoiceNumber, Status: "pending",
		Instructions: map[string]string{"method": "external", "message": "Complete payment using the configured gateway."}}, nil
}

func (p *hmacProvider) VerifyWebhook(ctx context.Context, header http.Header, body []byte) (*Event, error) {
	sig := header.Get("X-Signature")
	var tsStr, v1 string
	for _, part := range strings.Split(sig, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			tsStr = kv[1]
		case "v1":
			v1 = kv[1]
		}
	}
	if tsStr == "" || v1 == "" {
		return nil, ErrInvalidSignature
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || time.Since(time.Unix(ts, 0)) > 5*time.Minute || time.Until(time.Unix(ts, 0)) > 5*time.Minute {
		return nil, ErrInvalidSignature
	}
	mac := hmac.New(sha256.New, p.secret)
	mac.Write([]byte(tsStr))
	mac.Write([]byte("."))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(v1)), []byte(expected)) != 1 {
		return nil, ErrInvalidSignature
	}
	var n struct {
		EventID       string  `json:"event_id"`
		InvoiceNumber string  `json:"invoice_number"`
		ProviderRef   string  `json:"provider_ref"`
		Status        string  `json:"status"`
		Amount        float64 `json:"amount"`
		Currency      string  `json:"currency"`
		Method        string  `json:"method"`
	}
	if err := json.Unmarshal(body, &n); err != nil {
		return nil, fmt.Errorf("webhook payload: %w", err)
	}
	if n.EventID == "" || n.InvoiceNumber == "" {
		return nil, errors.New("webhook payload missing event_id or invoice_number")
	}
	cur := n.Currency
	if cur == "" {
		cur = "IDR"
	}
	return &Event{Provider: "hmac", EventID: "hmac:" + n.EventID, InvoiceNumber: n.InvoiceNumber,
		ProviderRef: n.ProviderRef, Status: n.Status, Method: n.Method, Amount: n.Amount, Currency: cur, Raw: body}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
