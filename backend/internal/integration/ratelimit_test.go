package integration_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"universalscraper/internal/ratelimit"
)

// TestSharedRateLimiterAcrossInstances proves that two independent limiters
// (standing in for two API processes) share the same counter, and that the
// increment is atomic under concurrency.
func TestSharedRateLimiterAcrossInstances(t *testing.T) {
	h := requireSuite(t)
	second, err := sql.Open("mysql", testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := second.Ping(); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	a := ratelimit.New(h.app.DB, "itest", 5, time.Minute)
	b := ratelimit.New(second, "itest", 5, time.Minute)
	key := fmt.Sprintf("cross-%d", time.Now().UnixNano())

	for i := 0; i < 5; i++ {
		decision, err := a.Allow(ctx, key)
		if err != nil {
			t.Fatalf("allow %d: %v", i, err)
		}
		if !decision.Allowed {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	decision, err := b.Allow(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed {
		t.Fatal("second instance did not observe the shared limit")
	}
	if decision.RetryAfter <= 0 {
		t.Fatalf("retry-after = %v", decision.RetryAfter)
	}
	if decision.Remaining != 0 {
		t.Fatalf("remaining = %d", decision.Remaining)
	}
}

func TestSharedRateLimiterIsAtomic(t *testing.T) {
	h := requireSuite(t)
	limiter := ratelimit.New(h.app.DB, "itest-atomic", 5, time.Minute)
	key := fmt.Sprintf("atomic-%d", time.Now().UnixNano())

	var allowed int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := limiter.Allow(context.Background(), key)
			if err == nil && decision.Allowed {
				atomic.AddInt32(&allowed, 1)
			}
		}()
	}
	wg.Wait()
	if allowed != 5 {
		t.Fatalf("allowed = %d, want exactly 5", allowed)
	}

	if _, err := limiter.Prune(context.Background()); err != nil {
		t.Fatalf("prune: %v", err)
	}
}
