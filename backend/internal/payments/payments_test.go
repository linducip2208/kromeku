package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestHMACProviderWebhook(t *testing.T) {
	secret := "whsec_test_secret"
	p := &hmacProvider{secret: []byte(secret)}
	body := []byte(`{"event_id":"evt_1","invoice_number":"INV-2026-000001","provider_ref":"trx_1","status":"succeeded","amount":199000,"currency":"IDR","method":"va"}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	sig := "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	h := http.Header{}
	h.Set("X-Signature", sig)

	ev, err := p.VerifyWebhook(context.Background(), h, body)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Status != "succeeded" || ev.InvoiceNumber != "INV-2026-000001" || ev.Amount != 199000 {
		t.Fatalf("unexpected event: %+v", ev)
	}

	// Tampered body
	if _, err := p.VerifyWebhook(context.Background(), h, []byte(`{"event_id":"evt_1"}`)); err == nil {
		t.Fatal("tampered body accepted")
	}
	// Stale timestamp
	old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	mac2 := hmac.New(sha256.New, []byte(secret))
	mac2.Write([]byte(old))
	mac2.Write([]byte("."))
	mac2.Write(body)
	h2 := http.Header{}
	h2.Set("X-Signature", "t="+old+",v1="+hex.EncodeToString(mac2.Sum(nil)))
	if _, err := p.VerifyWebhook(context.Background(), h2, body); err == nil {
		t.Fatal("stale webhook accepted")
	}
	// Missing header
	if _, err := p.VerifyWebhook(context.Background(), http.Header{}, body); err == nil {
		t.Fatal("unsigned webhook accepted")
	}
}

func TestMidtransSignature(t *testing.T) {
	p := &midtransProvider{serverKey: "SB-Mid-server-test"}
	body := []byte(`{"order_id":"INV-2026-000002","status_code":"200","gross_amount":"199000.00","transaction_status":"settlement","transaction_id":"trx_9","payment_type":"bank_transfer","currency":"IDR","signature_key":"` + midtransSig("INV-2026-000002", "200", "199000.00", "SB-Mid-server-test") + `"}`)
	ev, err := p.VerifyWebhook(context.Background(), http.Header{}, body)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Status != "succeeded" || ev.Amount != 199000 {
		t.Fatalf("event = %+v", ev)
	}
	bad := []byte(`{"order_id":"INV-2026-000002","status_code":"200","gross_amount":"1.00","transaction_status":"settlement","transaction_id":"trx_9","signature_key":"deadbeef"}`)
	if _, err := p.VerifyWebhook(context.Background(), http.Header{}, bad); err == nil {
		t.Fatal("bad signature accepted")
	}
}

func midtransSig(order, status, gross, key string) string {
	sum := sha512.Sum512([]byte(order + status + gross + key))
	return hex.EncodeToString(sum[:])
}

func TestXenditCallbackToken(t *testing.T) {
	p := &xenditProvider{callbackToken: "callback-token-123"}
	body := []byte(`{"id":"inv_1","external_id":"INV-2026-000003","status":"PAID","paid_amount":150000,"payment_method":"BANK_TRANSFER","currency":"IDR"}`)
	h := http.Header{}
	h.Set("X-Callback-Token", "callback-token-123")
	ev, err := p.VerifyWebhook(context.Background(), h, body)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Status != "succeeded" || ev.Amount != 150000 {
		t.Fatalf("event = %+v", ev)
	}
	h.Set("X-Callback-Token", "wrong")
	if _, err := p.VerifyWebhook(context.Background(), h, body); err == nil {
		t.Fatal("wrong callback token accepted")
	}
}

func TestProviderAvailability(t *testing.T) {
	providers := BuildProviders(map[string]string{})
	if _, ok := providers["manual"]; !ok {
		t.Fatal("manual provider must always exist")
	}
	if _, ok := providers["midtrans"]; ok {
		t.Fatal("midtrans must be disabled without a key")
	}
	providers = BuildProviders(map[string]string{"midtrans_server_key": "x", "xendit_callback_token": "y", "hmac_webhook_secret": "z"})
	for _, name := range []string{"midtrans", "xendit", "hmac"} {
		if _, ok := providers[name]; !ok {
			t.Errorf("%s should be enabled", name)
		}
	}
	if !providers["manual"].Enabled() {
		t.Fatal("manual disabled")
	}
}

var _ = fmt.Sprintf
