package mail

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP accepts one message and returns what the client sent. It implements
// just enough of RFC 5321 for the mailer: greeting, EHLO, MAIL, RCPT, DATA, QUIT.
func fakeSMTP(t *testing.T) (port int, received func() string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	var mu sync.Mutex
	var body strings.Builder
	done := make(chan struct{})

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		write := func(s string) { _, _ = rw.WriteString(s + "\r\n"); _ = rw.Flush() }
		write("220 fake ESMTP ready")
		inData := false
		for {
			line, err := rw.ReadString('\n')
			if err != nil {
				break
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					write("250 2.0.0 queued")
					continue
				}
				mu.Lock()
				body.WriteString(line + "\n")
				mu.Unlock()
				continue
			}
			switch {
			case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
				write("250-fake")
				write("250 8BITMIME")
			case strings.HasPrefix(line, "MAIL FROM:"), strings.HasPrefix(line, "RCPT TO:"):
				write("250 2.1.0 ok")
			case line == "DATA":
				inData = true
				write("354 end with <CRLF>.<CRLF>")
			case line == "QUIT":
				write("221 bye")
				close(done)
				return
			default:
				write("250 ok")
			}
		}
	}()

	return ln.Addr().(*net.TCPAddr).Port, func() string {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		mu.Lock()
		defer mu.Unlock()
		return body.String()
	}
}

func TestSMTPEndToEnd(t *testing.T) {
	port, received := fakeSMTP(t)
	sender := New(Config{
		Host: "127.0.0.1", Port: port,
		From: "no-reply@test.local", FromName: "Universal Scraper",
	})
	if sender == nil {
		t.Fatal("mailer should be enabled")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := "Hello,\n\nReset your password: https://example.test/reset-password?token=abc\n"
	if err := sender.Send(ctx, Message{To: "owner@test.local", Subject: "Reset your password", Body: body}); err != nil {
		t.Fatalf("send: %v", err)
	}

	raw := received()
	for _, want := range []string{
		"From: Universal Scraper <no-reply@test.local>",
		"To: owner@test.local",
		"Subject: Reset your password",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"token=abc",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("message missing %q\n---\n%s", want, raw)
		}
	}
	if strings.Contains(raw, "\r") {
		t.Fatal("unexpected bare CR in transmitted message")
	}
}

func TestSMTPRejectsHeaderInjection(t *testing.T) {
	port, _ := fakeSMTP(t)
	sender := New(Config{Host: "127.0.0.1", Port: port, From: "no-reply@test.local"})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := sender.Send(ctx, Message{To: "victim@test.local\r\nBcc: attacker@evil.test", Subject: "hi"}); err == nil {
		t.Fatal("recipient with CRLF must be rejected")
	}
	if err := sender.Send(ctx, Message{To: "victim@test.local", Subject: "hi\r\nBcc: attacker@evil.test"}); err == nil {
		t.Fatal("subject with CRLF must be rejected")
	}
	if err := sender.Send(ctx, Message{To: "victim@test.local", Subject: "hi", Body: strings.Repeat("x", 10)}); err != nil {
		t.Fatalf("valid message after rejects: %v", err)
	}
}
