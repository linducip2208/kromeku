package mail

import (
	"strings"
	"testing"
)

func TestNewDisabledWithoutConfig(t *testing.T) {
	if New(Config{}) != nil {
		t.Fatal("mailer should be nil when SMTP is not configured")
	}
	if New(Config{Host: "smtp.example.com"}) != nil {
		t.Fatal("mailer should require a From address")
	}
	s := New(Config{Host: "smtp.example.com", From: "no-reply@example.com"})
	if s == nil {
		t.Fatal("mailer should be enabled with host and from")
	}
}

func TestSanitizeName(t *testing.T) {
	got := sanitizeName("Universal\r\nScraper \"Team\"")
	if strings.ContainsAny(got, "\r\n\"") {
		t.Fatalf("sanitizeName left unsafe characters: %q", got)
	}
}
