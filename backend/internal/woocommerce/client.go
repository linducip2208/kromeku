// Package woocommerce publishes products to WooCommerce stores through the
// official REST API (wc/v3) and keeps a per-store mapping.
package woocommerce

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxResponseBytes = 4 << 20

type APIError struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("woocommerce %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("woocommerce %d: %s", e.Status, e.Message)
}

type Client struct {
	base       string
	apiVersion string
	key        string
	secret     string
	http       *http.Client
}

// NewClient validates the store URL. Plain HTTP is accepted only for loopback
// hosts so tests and local development work without weakening production.
// Private and link-local destinations are blocked unless the operator opts in
// with WOOCOMMERCE_ALLOW_PRIVATE_HOSTS=true (needed for local test stores).
func NewClient(baseURL, apiVersion, key, secret string, verifySSL bool) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("store URL must be a valid http(s) URL")
	}
	if u.User != nil {
		return nil, errors.New("store URL must not contain credentials")
	}
	allowPrivate := allowPrivateHosts()
	if u.Scheme == "http" && !(allowPrivate && isLoopback(u.Hostname())) {
		return nil, errors.New("WooCommerce requires HTTPS outside a local test store")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		if err := guardAddress(ip.String(), allowPrivate); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(key) == "" || strings.TrimSpace(secret) == "" {
		return nil, errors.New("consumer key and secret are required")
	}
	if apiVersion == "" {
		apiVersion = "wc/v3"
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	dialer.Control = func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return errors.New("invalid network address")
		}
		return guardAddress(host, allowPrivate)
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !verifySSL}, // #nosec G402 -- operator-controlled per store
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          20,
		IdleConnTimeout:       60 * time.Second,
	}
	return &Client{
		base:       baseURL + "/wp-json/" + apiVersion,
		apiVersion: apiVersion,
		key:        strings.TrimSpace(key),
		secret:     strings.TrimSpace(secret),
		http:       &http.Client{Timeout: 30 * time.Second, Transport: transport},
	}, nil
}

func allowPrivateHosts() bool {
	return strings.EqualFold(os.Getenv("WOOCOMMERCE_ALLOW_PRIVATE_HOSTS"), "true")
}

// guardAddress blocks SSRF targets. Loopback and RFC1918 ranges are refused
// unless the deployment explicitly allows local stores.
func guardAddress(host string, allowPrivate bool) error {
	ip := net.ParseIP(host)
	if ip == nil {
		return errors.New("store host did not resolve to an IP address")
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return errors.New("WooCommerce store host resolves to a blocked address")
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		if allowPrivate {
			return nil
		}
		return errors.New("WooCommerce store host resolves to a private address")
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

type Category struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type ProductResponse struct {
	ID        int64  `json:"id"`
	SKU       string `json:"sku"`
	Permalink string `json:"permalink"`
	Status    string `json:"status"`
}

type VariationResponse struct {
	ID     int64  `json:"id"`
	SKU    string `json:"sku"`
	Status string `json:"status"`
}

type RemoteProduct struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	RegularPrice  string `json:"regular_price"`
	SalePrice     string `json:"sale_price"`
	Price         string `json:"price"`
	StockQuantity *int   `json:"stock_quantity"`
	StockStatus   string `json:"stock_status"`
	Status        string `json:"status"`
	Permalink     string `json:"permalink"`
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, body any) ([]byte, http.Header, error) {
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, nil, err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader) // #nosec G704 -- dialer rejects private and link-local targets
	if err != nil {
		return nil, nil, err
	}
	req.SetBasicAuth(c.key, c.secret)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Kromeku/1.0 (+woocommerce-publisher)")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req) // #nosec G704 -- guardAddress runs on every dial
	if err != nil {
		return nil, nil, fmt.Errorf("woocommerce request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var parsed struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &parsed)
		if parsed.Message == "" {
			parsed.Message = strings.TrimSpace(string(data))
			if len(parsed.Message) > 300 {
				parsed.Message = parsed.Message[:300]
			}
		}
		return nil, resp.Header, &APIError{Status: resp.StatusCode, Code: parsed.Code, Message: parsed.Message}
	}
	return data, resp.Header, nil
}

func (c *Client) Ping(ctx context.Context) error {
	_, _, err := c.request(ctx, http.MethodGet, "/products", url.Values{"per_page": {"1"}}, nil)
	return err
}

func (c *Client) Categories(ctx context.Context) ([]Category, error) {
	out := []Category{}
	for page := 1; page <= 20; page++ {
		data, headers, err := c.request(ctx, http.MethodGet, "/products/categories", url.Values{
			"per_page":   {"100"},
			"page":       {strconv.Itoa(page)},
			"hide_empty": {"false"},
		}, nil)
		if err != nil {
			return nil, err
		}
		var batch []Category
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, fmt.Errorf("decode categories: %w", err)
		}
		out = append(out, batch...)
		totalPages, _ := strconv.Atoi(headers.Get("X-WP-TotalPages"))
		if totalPages == 0 || page >= totalPages || len(batch) == 0 {
			break
		}
	}
	return out, nil
}

func (c *Client) CreateProduct(ctx context.Context, payload map[string]any) (*ProductResponse, error) {
	data, _, err := c.request(ctx, http.MethodPost, "/products", nil, payload)
	if err != nil {
		return nil, err
	}
	var product ProductResponse
	if err := json.Unmarshal(data, &product); err != nil {
		return nil, fmt.Errorf("decode product: %w", err)
	}
	if product.ID == 0 {
		return nil, errors.New("woocommerce returned no product id")
	}
	return &product, nil
}

func (c *Client) UpdateProduct(ctx context.Context, remoteID int64, payload map[string]any) (*ProductResponse, error) {
	data, _, err := c.request(ctx, http.MethodPut, "/products/"+strconv.FormatInt(remoteID, 10), nil, payload)
	if err != nil {
		return nil, err
	}
	var product ProductResponse
	if err := json.Unmarshal(data, &product); err != nil {
		return nil, fmt.Errorf("decode product: %w", err)
	}
	return &product, nil
}

func (c *Client) GetProduct(ctx context.Context, remoteID int64) (*RemoteProduct, error) {
	data, _, err := c.request(ctx, http.MethodGet, "/products/"+strconv.FormatInt(remoteID, 10), nil, nil)
	if err != nil {
		return nil, err
	}
	var product RemoteProduct
	if err := json.Unmarshal(data, &product); err != nil {
		return nil, fmt.Errorf("decode product: %w", err)
	}
	return &product, nil
}

func (c *Client) CreateVariation(ctx context.Context, productID int64, payload map[string]any) (*VariationResponse, error) {
	data, _, err := c.request(ctx, http.MethodPost, "/products/"+strconv.FormatInt(productID, 10)+"/variations", nil, payload)
	if err != nil {
		return nil, err
	}
	var variation VariationResponse
	if err := json.Unmarshal(data, &variation); err != nil {
		return nil, fmt.Errorf("decode variation: %w", err)
	}
	return &variation, nil
}

func (c *Client) UpdateVariation(ctx context.Context, productID, variationID int64, payload map[string]any) (*VariationResponse, error) {
	path := "/products/" + strconv.FormatInt(productID, 10) + "/variations/" + strconv.FormatInt(variationID, 10)
	data, _, err := c.request(ctx, http.MethodPut, path, nil, payload)
	if err != nil {
		return nil, err
	}
	var variation VariationResponse
	if err := json.Unmarshal(data, &variation); err != nil {
		return nil, fmt.Errorf("decode variation: %w", err)
	}
	return &variation, nil
}

func (c *Client) DeleteVariation(ctx context.Context, productID, variationID int64) error {
	_, _, err := c.request(ctx, http.MethodDelete, "/products/"+strconv.FormatInt(productID, 10)+"/variations/"+strconv.FormatInt(variationID, 10), url.Values{"force": {"true"}}, nil)
	return err
}
