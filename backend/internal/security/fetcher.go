package security

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	ErrBlockedTarget   = errors.New("target address is not permitted")
	ErrInvalidScheme   = errors.New("only http and https URLs are permitted")
	ErrTooManyRedirect = errors.New("too many redirects")
	ErrBodyTooLarge    = errors.New("response body exceeds configured limit")
)

// FetcherConfig controls the hardened outbound HTTP client used for scraping.
type FetcherConfig struct {
	Timeout      time.Duration
	MaxBytes     int64
	MaxRedirects int
	UserAgent    string
	AllowedPorts []int
}

// Fetcher performs SSRF-hardened outbound requests. IP addresses are resolved
// and validated before connecting, and the connection is pinned to the
// validated IP so a second DNS answer cannot be used to reach internal hosts
// (DNS rebinding). Redirects are re-validated by the same rules.
type Fetcher struct {
	client       *http.Client
	maxBytes     int64
	maxRedirects int
	allowedPorts map[int]bool
	userAgent    string
	allowPrivate bool // test-only; never enabled by configuration
}

type FetchResult struct {
	URL         string
	FinalURL    string
	Status      int
	Header      http.Header
	Body        []byte
	ContentType string
	FetchedAt   time.Time
}

func NewFetcher(cfg FetcherConfig) *Fetcher {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 20 * time.Second
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = 8 << 20
	}
	if cfg.MaxRedirects <= 0 {
		cfg.MaxRedirects = 5
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "UniversalScraperBot/1.0 (+https://universal-scraper.example/bot)"
	}
	ports := map[int]bool{80: true, 443: true}
	if len(cfg.AllowedPorts) > 0 {
		ports = map[int]bool{}
		for _, p := range cfg.AllowedPorts {
			ports[p] = true
		}
	}
	f := &Fetcher{maxBytes: cfg.MaxBytes, maxRedirects: cfg.MaxRedirects, allowedPorts: ports}

	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	resolver := net.DefaultResolver

	transport := &http.Transport{
		Proxy:                 nil, // never honor ambient proxy env vars: they can proxy to internal hosts
		DialContext:           f.safeDialContext(dialer, resolver),
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, ServerName: ""},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: cfg.Timeout,
		MaxIdleConns:          50,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       60 * time.Second,
	}
	f.client = &http.Client{
		Timeout:   cfg.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= f.maxRedirects {
				return ErrTooManyRedirect
			}
			if err := f.ValidateURL(req.URL); err != nil {
				return err
			}
			// Drop credentials when the redirect leaves the original origin.
			if len(via) > 0 && !sameOrigin(via[0].URL, req.URL) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
	f.userAgent = cfg.UserAgent
	return f
}

func (f *Fetcher) ValidateURL(u *url.URL) error {
	if u == nil {
		return errors.New("nil url")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ErrInvalidScheme
	}
	if u.User != nil {
		return errors.New("URLs with embedded credentials are not permitted")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("missing host")
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return errors.New("invalid port")
		}
		port = n
	}
	if !f.allowedPorts[port] && !f.allowPrivate {
		return fmt.Errorf("%w: port %d", ErrBlockedTarget, port)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if f.isBlockedAddr(ip.Unmap()) {
			return fmt.Errorf("%w: literal address", ErrBlockedTarget)
		}
		return nil
	}
	// Reject "obvious" metadata hostnames early; DNS validation still applies.
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
		lower == "metadata.google.internal" || lower == "metadata" ||
		strings.HasSuffix(lower, ".internal") || strings.HasSuffix(lower, ".local") {
		return fmt.Errorf("%w: hostname", ErrBlockedTarget)
	}
	return nil
}

func (f *Fetcher) safeDialContext(dialer *net.Dialer, resolver *net.Resolver) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, portStr, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 || (!f.allowedPorts[port] && !f.allowPrivate) {
			return nil, fmt.Errorf("%w: port", ErrBlockedTarget)
		}
		// Resolve once. Every answer must be public: a resolver returning a mix
		// of public and private records is treated as hostile.
		ips, err := resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("resolve host: %w", err)
		}
		if len(ips) == 0 {
			return nil, errors.New("host did not resolve")
		}
		var chosen netip.Addr
		for _, ip := range ips {
			ip = ip.Unmap()
			if f.isBlockedAddr(ip) {
				return nil, fmt.Errorf("%w: resolved to blocked address", ErrBlockedTarget)
			}
			if !chosen.IsValid() {
				chosen = ip
			}
		}
		if !chosen.IsValid() {
			return nil, ErrBlockedTarget
		}
		return dialer.DialContext(ctx, network, netip.AddrPortFrom(chosen, uint16(port)).String()) // #nosec G115 -- port is validated to 1..65535 above
	}
}

// isBlockedAddr returns true for addresses that must never be reachable through
// user-supplied URLs: loopback, RFC1918, link-local (including cloud metadata),
// CGNAT, documentation, benchmarking, multicast, and IPv6 special ranges.
func (f *Fetcher) isBlockedAddr(ip netip.Addr) bool {
	if f.allowPrivate {
		return false
	}
	if !ip.IsValid() {
		return true
	}
	if ip.Is4() {
		b := ip.As4()
		switch {
		case b[0] == 0, b[0] == 10, b[0] == 127:
			return true
		case b[0] == 100 && b[1] >= 64 && b[1] <= 127: // 100.64/10
			return true
		case b[0] == 169 && b[1] == 254: // link-local + metadata
			return true
		case b[0] == 172 && b[1] >= 16 && b[1] <= 31:
			return true
		case b[0] == 192 && b[1] == 168:
			return true
		case b[0] == 192 && b[1] == 0 && b[2] == 0: // 192.0.0.0/24
			return true
		case b[0] == 198 && (b[1] == 18 || b[1] == 19):
			return true
		case b[0] == 198 && b[1] == 51 && b[2] == 100: // TEST-NET-2
			return true
		case b[0] == 203 && b[1] == 0 && b[2] == 113: // TEST-NET-3
			return true
		case b[0] >= 224, b[0] == 255:
			return true
		}
		// 192.0.2.0/24 documentation range
		if b[0] == 192 && b[1] == 0 && b[2] == 2 {
			return true
		}
		return false
	}
	if ip.Is6() {
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.IsMulticast() || ip.IsUnspecified() {
			return true
		}
		if ip.Is4In6() {
			return f.isBlockedAddr(ip.Unmap())
		}
		// fc00::/7 unique local
		if ip.As16()[0]&0xfe == 0xfc {
			return true
		}
		// 2001:db8::/32 documentation
		b := ip.As16()
		if b[0] == 0x20 && b[1] == 0x01 && b[2] == 0x0d && b[3] == 0xb8 {
			return true
		}
		// 64:ff9b::/96 NAT64 (may map to private IPv4)
		if b[0] == 0x00 && b[1] == 0x64 && b[2] == 0xff && b[3] == 0x9b {
			return true
		}
		return false
	}
	return true
}

// Fetch retrieves a URL with size, timeout and content-type limits.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string, headers map[string]string, maxBytes int64) (*FetchResult, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid URL")
	}
	if u.Scheme == "" {
		u.Scheme = "https"
	}
	if err := f.ValidateURL(u); err != nil {
		return nil, err
	}
	// Guard against credentials sneaking in through percent-encoding.
	if u.User != nil {
		return nil, errors.New("URLs with embedded credentials are not permitted")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "id-ID,id;q=0.9,en-US;q=0.8,en;q=0.7")
	for k, v := range headers {
		switch strings.ToLower(k) {
		case "authorization", "cookie", "host", "user-agent", "proxy-authorization":
			continue // never forward caller credentials to arbitrary hosts
		}
		req.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, normalizeNetErr(err)
	}
	defer resp.Body.Close()
	limit := f.maxBytes
	if maxBytes > 0 && maxBytes < limit {
		limit = maxBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, ErrBodyTooLarge
	}
	ct := resp.Header.Get("Content-Type")
	if mt, _, err := mime.ParseMediaType(ct); err == nil {
		ct = mt
	}
	return &FetchResult{
		URL:         rawURL,
		FinalURL:    resp.Request.URL.String(),
		Status:      resp.StatusCode,
		Header:      resp.Header,
		Body:        body,
		ContentType: ct,
		FetchedAt:   start.UTC(),
	}, nil
}

func normalizeNetErr(err error) error {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("upstream request timed out: %w", err)
	}
	return err
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// IsPublicHTTPURL is a cheap pre-check used by request validation so that
// obviously unsafe URLs are rejected with a 422 before any network activity.
func IsPublicHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return false
		}
	}
	return true
}
