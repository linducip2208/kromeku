package connectors

import (
	"context"
	"net/url"
	"strings"

	"universalscraper/internal/domain"
	"universalscraper/internal/extract"
)

// Generic handles any public HTML page using JSON-LD, microdata, Open Graph,
// embedded state and DOM heuristics.
type Generic struct{}

func (Generic) Key() string     { return "generic" }
func (Generic) Name() string    { return "Generic Website" }
func (Generic) Version() string { return "1.0.0" }
func (Generic) Priority() int   { return 0 }
func (Generic) Match(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https")
}

func (Generic) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	return extractProduct(in, extract.Selectors{}, "generic")
}

func extractProduct(in Input, sel extract.Selectors, connectorKey string) (*domain.Product, error) {
	page, err := extract.Parse(in.HTML, in.ContentType, in.URL)
	if err != nil {
		return nil, err
	}
	p, warnings, err := extract.Build(page, extract.Hints{Connector: connectorKey, Selectors: sel, Now: in.FetchedAt})
	if err != nil {
		return nil, err
	}
	p.Warnings = append(p.Warnings, warnings...)
	if p.SourceName == "" {
		p.SourceName = strings.TrimPrefix(strings.ToLower(in.URL.Hostname()), "www.")
	}
	return p, nil
}
