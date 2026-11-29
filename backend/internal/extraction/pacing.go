package extraction

import (
	"context"
	"strings"
	"time"
)

// hostPace returns the minimum spacing between outbound fetches for a host.
// Marketplace hosts are paced conservatively; ordinary sites are not delayed.
func hostPace(host string) time.Duration {
	h := strings.ToLower(host)
	switch {
	case strings.Contains(h, "shopee."):
		return 1200 * time.Millisecond
	case strings.Contains(h, "tokopedia.com"):
		return 800 * time.Millisecond
	default:
		return 0
	}
}

// waitHost reserves the next fetch slot for a host. Reservations are serialized
// per process so concurrent workers cannot all fetch the same marketplace at once.
func (s *Service) waitHost(ctx context.Context, host string) error {
	interval := hostPace(host)
	if interval <= 0 {
		return nil
	}
	s.paceMu.Lock()
	now := time.Now()
	next := s.lastHost[host]
	if next.Before(now) {
		next = now
	}
	s.lastHost[host] = next.Add(interval)
	s.paceMu.Unlock()

	delay := next.Sub(now)
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
