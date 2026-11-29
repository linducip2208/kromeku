package connectors

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"universalscraper/internal/domain"
	"universalscraper/internal/extract"
)

var ErrSiteRequiresBrowser = errors.New("this marketplace renders product data in the browser; use the Chrome extension to extract this page")

var (
	shopeeDottedID = regexp.MustCompile(`-i\.(\d+)\.(\d+)`)
	shopeePathID   = regexp.MustCompile(`/product/(\d+)/(\d+)`)
)

// shopeeItemID extracts the public item id from both Shopee URL shapes.
func shopeeItemID(u *url.URL) string {
	if u == nil {
		return ""
	}
	if m := shopeeDottedID.FindStringSubmatch(u.Path); len(m) == 3 {
		return m[2]
	}
	if m := shopeePathID.FindStringSubmatch(u.Path); len(m) == 3 {
		return m[2]
	}
	return ""
}

type Shopee struct{}

func (Shopee) Key() string     { return "shopee" }
func (Shopee) Name() string    { return "Shopee" }
func (Shopee) Version() string { return "1.0.0" }
func (Shopee) Priority() int   { return 90 }

func (Shopee) Match(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.Contains(host, "shopee.")
}

func (Shopee) Detect(p *extract.Page) bool { return p != nil }

var (
	shopeePriceRe   = regexp.MustCompile(`(?i)\bRp\s?([0-9][0-9.]{2,})`)
	shopeeChallenge = []string{"verify you are human", "captcha", "access denied", "are you a robot"}
)

func (Shopee) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	sel := extract.Selectors{
		Title:       []string{"h1", "[class*=product-name]", "[data-testid*=product-name]"},
		Price:       []string{"[class*=price]", "[data-testid*=price]"},
		Description: []string{"[class*=product-detail]", "#product-detail", "[class*=description]"},
		Images:      []string{"[class*=product-image] img", "[class*=gallery] img"},
		Rating:      []string{"[class*=rating]"},
	}
	p, err := extractProduct(in, sel, "shopee")
	if err != nil {
		page, _ := extract.Parse(in.HTML, in.ContentType, in.URL)
		text := ""
		if page != nil {
			text = strings.ToLower(page.Text())
		}
		for _, marker := range shopeeChallenge {
			if strings.Contains(text, marker) {
				return nil, errors.New("Shopee returned an anti-bot challenge. Kromeku does not bypass bot protection; use the Chrome extension while browsing normally")
			}
		}
		return nil, ErrSiteRequiresBrowser
	}
	// Shopee's embedded state stores prices in 1/100000 units in some surfaces.
	// Cross-check against a visible "Rp ..." amount before applying the scale.
	if p.Currency == "IDR" && p.Price != nil {
		if fixed, ok := shopeeFixMicroUnits(*p.Price, in.HTML); ok {
			p.Price = &fixed
			p.Warnings = append(p.Warnings, "price normalized from Shopee micro-unit representation")
		}
	}
	if p.SellerName == "" {
		if v := firstMatch(string(in.HTML), `"shop_name"\s*:\s*"([^"]+)"`); v != "" {
			p.SellerName = v
		}
	}
	if p.ExternalID == "" {
		p.ExternalID = shopeeItemID(in.URL)
	}
	return p, nil
}

func shopeeFixMicroUnits(price float64, htmlBody []byte) (float64, bool) {
	if price < 1_000_000 {
		return 0, false
	}
	scaled := price / 100000
	for _, m := range shopeePriceRe.FindAllStringSubmatch(string(htmlBody), 50) {
		if len(m) < 2 {
			continue
		}
		raw := strings.ReplaceAll(m[1], ".", "")
		var visible float64
		if _, err := fmtSscan(raw, &visible); err != nil {
			continue
		}
		if visible <= 0 {
			continue
		}
		diff := visible - scaled
		if diff < 0 {
			diff = -diff
		}
		if diff/maxF(visible, 1) < 0.01 {
			return scaled, true
		}
	}
	return 0, false
}

type Tokopedia struct{}

func (Tokopedia) Key() string     { return "tokopedia" }
func (Tokopedia) Name() string    { return "Tokopedia" }
func (Tokopedia) Version() string { return "1.0.0" }
func (Tokopedia) Priority() int   { return 90 }

func (Tokopedia) Match(u *url.URL) bool {
	if u == nil {
		return false
	}
	return strings.Contains(strings.ToLower(u.Hostname()), "tokopedia.com")
}

func (Tokopedia) Detect(p *extract.Page) bool { return p != nil }

func (Tokopedia) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	sel := extract.Selectors{
		Title:         []string{"h1[data-testid*=ProductName]", "h1[data-testid*=product]", "h1"},
		Price:         []string{"[data-testid*=ProductPrice]", "[data-testid*=price]", "[class*=price]"},
		OriginalPrice: []string{"[data-testid*=OriginalPrice]", "del", "s"},
		Description:   []string{"[data-testid*=Description]", "[class*=description]", "#description"},
		Images:        []string{"[data-testid*=image] img", "[class*=image] img"},
		Seller:        []string{"[data-testid*=ShopName]", "[data-testid*=store]", "[class*=shop-name]"},
		Category:      []string{"[data-testid*=Breadcrumb] a", "[class*=breadcrumb] a"},
		Rating:        []string{"[data-testid*=Rating]"},
		SoldCount:     []string{"[data-testid*=Sold]"},
	}
	p, err := extractProduct(in, sel, "tokopedia")
	if err != nil {
		return nil, ErrSiteRequiresBrowser
	}
	return p, nil
}

// Custom is a configuration-driven adapter. Each source can define selectors
// without touching the engine.
type Custom struct {
	KeyName string
	Config  CustomConfig
}

type CustomConfig struct {
	Selectors extract.Selectors `json:"selectors"`
	Currency  string            `json:"currency"`
	Notes     string            `json:"notes"`
}

func NewCustom(key string, raw []byte) (*Custom, error) {
	var cfg CustomConfig
	if len(raw) > 0 {
		if err := jsonUnmarshal(raw, &cfg); err != nil {
			return nil, err
		}
	}
	if cfg.Selectors.Empty() {
		return nil, errors.New("custom connector requires at least one selector (title, price or images)")
	}
	if key == "" {
		key = "custom"
	}
	return &Custom{KeyName: key, Config: cfg}, nil
}

func (c *Custom) Key() string           { return c.KeyName }
func (c *Custom) Name() string          { return "Custom Website" }
func (c *Custom) Version() string       { return "1.0.0" }
func (c *Custom) Priority() int         { return 200 }
func (c *Custom) Match(u *url.URL) bool { return true }

func (c *Custom) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	page, err := extract.Parse(in.HTML, in.ContentType, in.URL)
	if err != nil {
		return nil, err
	}
	p, warnings, err := extract.Build(page, extract.Hints{
		Connector: "custom", Selectors: c.Config.Selectors,
		CurrencyDefault: c.Config.Currency, Now: in.FetchedAt,
	})
	if err != nil {
		return nil, err
	}
	p.Warnings = append(p.Warnings, warnings...)
	return p, nil
}

func firstMatch(s, pattern string) string {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return ""
	}
	m := re.FindStringSubmatch(s)
	if len(m) > 1 {
		return m[1]
	}
	return ""
}
