package extraction

import (
	"testing"
	"time"
)

func TestHostPace(t *testing.T) {
	cases := map[string]time.Duration{
		"shopee.co.id":      1200 * time.Millisecond,
		"www.shopee.com.my": 1200 * time.Millisecond,
		"tokopedia.com":     800 * time.Millisecond,
		"example.com":       0,
	}
	for host, want := range cases {
		if got := hostPace(host); got != want {
			t.Fatalf("hostPace(%q) = %v, want %v", host, got, want)
		}
	}
}
