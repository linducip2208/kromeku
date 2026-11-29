// Package connectors hosts the universal connector engine: a registry of
// versioned extractors with a shared contract.
package connectors

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"universalscraper/internal/domain"
	"universalscraper/internal/extract"
)

// Input is everything a connector may use. HTML is supplied by the caller so
// the same connector serves backend fetches and extension-submitted DOM.
type Input struct {
	URL         *url.URL
	HTML        []byte
	ContentType string
	SourceID    string
	Config      json.RawMessage
	FetchedAt   time.Time
}

type Connector interface {
	Key() string
	Name() string
	Version() string
	// Priority orders adapters: higher wins when several match.
	Priority() int
	// Match reports URL-level suitability (host/path patterns).
	Match(u *url.URL) bool
	// Extract parses HTML into the universal product schema.
	Extract(ctx context.Context, in Input) (*domain.Product, error)
}

// Detector is an optional interface for connectors that identify themselves
// from page content rather than the URL (Shopify, WooCommerce, WordPress).
type Detector interface {
	Detect(p *extract.Page) bool
}

type Info struct {
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Priority     int      `json:"priority"`
	BuiltIn      bool     `json:"built_in"`
	Capabilities []string `json:"capabilities"`
}

type Registry struct {
	mu    sync.RWMutex
	items map[string]Connector
}

func NewRegistry() *Registry { return &Registry{items: map[string]Connector{}} }

func (r *Registry) Register(c Connector) error {
	if c == nil {
		return fmt.Errorf("connector is nil")
	}
	key := strings.ToLower(strings.TrimSpace(c.Key()))
	if key == "" {
		return fmt.Errorf("connector key is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[key]; exists {
		return fmt.Errorf("connector %q already registered", key)
	}
	r.items[key] = c
	return nil
}

func (r *Registry) MustRegister(c Connector) {
	if err := r.Register(c); err != nil {
		panic(err)
	}
}

func (r *Registry) Get(key string) (Connector, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.items[strings.ToLower(strings.TrimSpace(key))]
	return c, ok
}

func (r *Registry) All() []Info {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Info, 0, len(r.items))
	for _, c := range r.items {
		out = append(out, Info{Key: c.Key(), Name: c.Name(), Version: c.Version(), Priority: c.Priority(),
			BuiltIn: c.Key() != "custom", Capabilities: capabilitiesFor(c.Key())})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority == out[j].Priority {
			return out[i].Key < out[j].Key
		}
		return out[i].Priority > out[j].Priority
	})
	return out
}

// Match returns URL matches ordered by priority.
func (r *Registry) Match(u *url.URL) []Connector {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Connector
	for _, c := range r.items {
		if c.Match(u) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Priority() > out[j].Priority() })
	return out
}

// Select chooses the best connector for a fetched page, preferring content
// detection over generic URL matching.
func (r *Registry) Select(u *url.URL, page *extract.Page) Connector {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var best Connector
	bestScore := -1
	for _, c := range r.items {
		score := -1
		if c.Match(u) {
			score = c.Priority() + 10
		}
		if page != nil {
			if d, ok := c.(Detector); ok && d.Detect(page) {
				score = c.Priority() + 100
			}
		}
		if score > bestScore {
			bestScore = score
			best = c
		}
	}
	return best
}

func capabilitiesFor(key string) []string {
	base := []string{"jsonld", "opengraph", "microdata", "dom"}
	switch key {
	case "shopee", "tokopedia":
		return append(base, "embedded_state", "adapter")
	case "shopify", "woocommerce":
		return append(base, "embedded_state", "structured_variants", "adapter")
	case "wordpress":
		return append(base, "content")
	case "custom":
		return []string{"selectors", "jsonld", "opengraph", "dom"}
	default:
		return base
	}
}

// BuildResult bundles extraction output with the connector used.
type BuildResult struct {
	Product   *domain.Product
	Connector string
	Version   string
	Warnings  []string
}

// ExtractWith runs a connector and stamps its identity onto the product.
func ExtractWith(ctx context.Context, c Connector, in Input) (*BuildResult, error) {
	p, err := c.Extract(ctx, in)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, extract.ErrNoProductData
	}
	p.Connector = c.Key()
	return &BuildResult{Product: p, Connector: c.Key(), Version: c.Version()}, nil
}
