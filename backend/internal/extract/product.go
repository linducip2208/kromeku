package extract

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"universalscraper/internal/catalog"
	"universalscraper/internal/domain"
)

var ErrNoProductData = errors.New("no product data found on the page")

// Selectors lets a custom connector override extraction with CSS selectors.
type Selectors struct {
	Title         []string `json:"title"`
	Price         []string `json:"price"`
	OriginalPrice []string `json:"original_price"`
	Description   []string `json:"description"`
	Images        []string `json:"images"`
	Brand         []string `json:"brand"`
	Category      []string `json:"category"`
	Seller        []string `json:"seller"`
	SKU           []string `json:"sku"`
	Stock         []string `json:"stock"`
	Rating        []string `json:"rating"`
	ReviewCount   []string `json:"review_count"`
	SoldCount     []string `json:"sold_count"`
	Attributes    []string `json:"attributes"`
	ExternalID    []string `json:"external_id"`
}

func (s Selectors) Empty() bool {
	return len(s.Title) == 0 && len(s.Price) == 0 && len(s.Images) == 0
}

type Hints struct {
	Connector       string
	Method          string
	Selectors       Selectors
	CurrencyDefault string
	Now             time.Time
}

type builder struct {
	p        *Page
	prod     domain.Product
	warnings []string
	methods  []string
}

// Build merges every extraction strategy into one universal product.
// Priority: custom selectors, JSON-LD, microdata, embedded JSON, Open Graph,
// then DOM heuristics. Higher-priority sources are never overwritten by lower.
func Build(p *Page, hints Hints) (*domain.Product, []string, error) {
	if p == nil || p.Doc == nil {
		return nil, nil, ErrEmptyDocument
	}
	b := &builder{p: p}
	b.prod.URL = p.URL.String()
	b.prod.Connector = hints.Connector
	b.prod.ExtractedAt = hints.Now
	if b.prod.ExtractedAt.IsZero() {
		b.prod.ExtractedAt = time.Now().UTC()
	}

	if !hints.Selectors.Empty() {
		b.applySelectors(hints.Selectors)
	}
	b.fromJSONLD()
	b.fromMicrodata()
	b.fromEmbedded()
	b.fromOpenGraph()
	b.fromDOM()

	if strings.TrimSpace(b.prod.Title) == "" {
		if t := p.Title(); t != "" {
			b.prod.Title = t
			b.addMethod("dom")
			b.warn("title derived from document <title>; verify accuracy")
		}
	}
	if strings.TrimSpace(b.prod.Title) == "" {
		return nil, b.warnings, ErrNoProductData
	}
	b.finishCurrency(hints.CurrencyDefault)
	if len(b.prod.Images) == 0 {
		b.warn("no product images found")
	}
	if b.prod.Price == nil {
		b.warn("price not found")
	}
	if b.prod.StockStatus == "" && b.prod.Stock == nil {
		b.warn("stock status not found")
	}
	b.prod.Method = hints.Method
	if b.prod.Method == "" {
		b.prod.Method = b.primaryMethod()
	}
	return &b.prod, b.warnings, nil
}

func (b *builder) warn(msg string) {
	for _, w := range b.warnings {
		if w == msg {
			return
		}
	}
	if len(b.warnings) < 20 {
		b.warnings = append(b.warnings, msg)
	}
}

func (b *builder) addMethod(m string) {
	for _, x := range b.methods {
		if x == m {
			return
		}
	}
	b.methods = append(b.methods, m)
}

func (b *builder) primaryMethod() string {
	if len(b.methods) == 0 {
		return "dom"
	}
	return b.methods[0]
}

func (b *builder) setTitle(v string) {
	if b.prod.Title == "" {
		if t := clean(v); t != "" {
			b.prod.Title = truncateRunes(t, 500)
		}
	}
}

func (b *builder) setDescription(v string) {
	if b.prod.Description == "" {
		v = stripHTML(v)
		if len(v) >= 10 {
			b.prod.Description = truncateRunes(v, 60000)
		}
	}
}

func (b *builder) setPrice(v *float64, currency string) {
	if b.prod.Price != nil || v == nil || *v <= 0 {
		return
	}
	b.prod.Price = v
	if b.prod.Currency == "" && len(currency) == 3 {
		b.prod.Currency = strings.ToUpper(currency)
	}
}

func (b *builder) setOriginal(v *float64) {
	if b.prod.OriginalPrice != nil || v == nil || *v <= 0 {
		return
	}
	if b.prod.Price != nil && *v <= *b.prod.Price {
		return
	}
	b.prod.OriginalPrice = v
}

func (b *builder) addImage(raw, alt string) {
	if raw == "" || len(b.prod.Images) >= 30 {
		return
	}
	u := b.p.Abs(raw)
	if u == "" || !(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
		return
	}
	lower := strings.ToLower(u)
	for _, bad := range []string{"logo", "icon", "sprite", "placeholder", "avatar", "badge", "pixel", "1x1", ".svg"} {
		if strings.Contains(lower, bad) {
			return
		}
	}
	for _, img := range b.prod.Images {
		if img.URL == u {
			return
		}
	}
	b.prod.Images = append(b.prod.Images, domain.Image{URL: u, Alt: truncateRunes(alt, 200), Position: len(b.prod.Images)})
}

func (b *builder) addAttr(name, value string) {
	name, value = clean(name), clean(value)
	if name == "" || value == "" || len(name) > 190 || len(value) > 1000 {
		return
	}
	if b.prod.Attributes == nil {
		b.prod.Attributes = map[string]string{}
	}
	if _, exists := b.prod.Attributes[name]; !exists && len(b.prod.Attributes) < 60 {
		b.prod.Attributes[name] = value
	}
}

func (b *builder) finishCurrency(fallback string) {
	cur := strings.ToUpper(strings.TrimSpace(b.prod.Currency))
	if len(cur) != 3 {
		cur = inferCurrency(b.p.URL)
		if fallback != "" {
			cur = strings.ToUpper(fallback)
		}
		if cur == "" {
			cur = "IDR"
		}
		b.warn("currency inferred as " + cur)
	}
	b.prod.Currency = cur
}

func inferCurrency(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case strings.HasSuffix(host, ".id"):
		return "IDR"
	case strings.HasSuffix(host, ".my"):
		return "MYR"
	case strings.HasSuffix(host, ".sg"):
		return "SGD"
	case strings.HasSuffix(host, ".ph"):
		return "PHP"
	case strings.HasSuffix(host, ".th"):
		return "THB"
	case strings.HasSuffix(host, ".vn"):
		return "VND"
	case strings.HasSuffix(host, ".co.uk"), strings.HasSuffix(host, ".uk"):
		return "GBP"
	case strings.HasSuffix(host, ".jp"):
		return "JPY"
	case strings.HasSuffix(host, ".kr"):
		return "KRW"
	case strings.HasSuffix(host, ".in"):
		return "INR"
	case strings.HasSuffix(host, ".br"):
		return "BRL"
	case strings.HasSuffix(host, ".de"), strings.HasSuffix(host, ".fr"), strings.HasSuffix(host, ".es"),
		strings.HasSuffix(host, ".it"), strings.HasSuffix(host, ".nl"), strings.HasSuffix(host, ".at"):
		return "EUR"
	default:
		return "USD"
	}
}

// ------------------------------------------------------------ custom rules ---

func (b *builder) applySelectors(s Selectors) {
	if v := firstSelectText(b.p, s.Title); v != "" {
		b.setTitle(v)
		b.addMethod("selectors")
	}
	if v := firstSelectText(b.p, s.Price); v != "" {
		if f, cur, ok := catalog.ParsePrice(v); ok {
			b.setPrice(&f, cur)
			b.addMethod("selectors")
		}
	}
	if v := firstSelectText(b.p, s.OriginalPrice); v != "" {
		if f, _, ok := catalog.ParsePrice(v); ok {
			b.setOriginal(&f)
		}
	}
	if v := firstSelectText(b.p, s.Description); v != "" {
		b.setDescription(v)
		b.addMethod("selectors")
	}
	for _, sel := range s.Images {
		for _, n := range b.p.Select(sel) {
			src := attr(n, "content")
			if src == "" {
				src = attr(n, "src")
			}
			if src == "" {
				src = attr(n, "data-src")
			}
			if src == "" && n.Data == "a" {
				src = attr(n, "href")
			}
			b.addImage(src, attr(n, "alt"))
		}
	}
	if v := firstSelectText(b.p, s.Brand); v != "" {
		b.prod.Brand = v
	}
	if v := firstSelectText(b.p, s.Category); v != "" {
		b.prod.Category = v
	}
	if v := firstSelectText(b.p, s.Seller); v != "" {
		b.prod.SellerName = v
	}
	if v := firstSelectText(b.p, s.SKU); v != "" {
		b.prod.SKU = v
	}
	if v := firstSelectText(b.p, s.ExternalID); v != "" {
		b.prod.ExternalID = v
	}
	if v := firstSelectText(b.p, s.Stock); v != "" {
		applyStockText(&b.prod, v)
	}
	if v := firstSelectText(b.p, s.Rating); v != "" {
		if f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err == nil && f >= 0 && f <= 5 {
			b.prod.Rating = &f
		}
	}
	if v := firstSelectText(b.p, s.ReviewCount); v != "" {
		if n := firstInt(v); n != nil {
			b.prod.ReviewCount = n
		}
	}
	if v := firstSelectText(b.p, s.SoldCount); v != "" {
		if n := firstInt(v); n != nil {
			b.prod.SoldCount = n
		}
	}
	for _, sel := range s.Attributes {
		for _, n := range b.p.Select(sel) {
			rowText := textContent(n)
			if rowText == "" {
				continue
			}
			parts := strings.SplitN(rowText, ":", 2)
			if len(parts) == 2 {
				b.addAttr(parts[0], parts[1])
			}
		}
	}
}

func firstSelectText(p *Page, selectors []string) string {
	for _, s := range selectors {
		if v := p.SelectText(s); v != "" {
			return v
		}
	}
	return ""
}

// -------------------------------------------------------------- microdata ---

func (b *builder) fromMicrodata() {
	root := findMicrodataProduct(b.p.Doc)
	if root == nil {
		return
	}
	b.setTitle(microProp(root, "name"))
	b.setDescription(microProp(root, "description"))
	if v := microProp(root, "sku"); v != "" && b.prod.SKU == "" {
		b.prod.SKU = v
	}
	if v := microProp(root, "category"); v != "" && b.prod.Category == "" {
		b.prod.Category = v
	}
	if v := microProp(root, "brand"); v != "" {
		if b.prod.Brand == "" {
			b.prod.Brand = v
		}
	}
	if v := microProp(root, "image"); v != "" {
		b.addImage(v, "")
	}
	if priceText := microProp(root, "price"); priceText != "" {
		if f, cur, ok := catalog.ParsePrice(priceText); ok {
			b.setPrice(&f, cur)
		}
	}
	if cur := microProp(root, "priceCurrency"); cur != "" && b.prod.Currency == "" {
		b.prod.Currency = strings.ToUpper(cur)
	}
	if av := microProp(root, "availability"); av != "" {
		b.applyAvailability(av)
	}
	if rv := microProp(root, "ratingValue"); rv != "" {
		if f, err := strconv.ParseFloat(strings.ReplaceAll(rv, ",", "."), 64); err == nil && f >= 0 && f <= 5 {
			b.prod.Rating = &f
		}
	}
	if rc := microProp(root, "reviewCount"); rc != "" {
		if n := firstInt(rc); n != nil {
			b.prod.ReviewCount = n
		}
	}
	b.addMethod("microdata")
}

func findMicrodataProduct(n *html.Node) *html.Node {
	var found *html.Node
	walk(n, func(x *html.Node) bool {
		if found != nil {
			return false
		}
		if x.Type == html.ElementNode && strings.Contains(strings.ToLower(attr(x, "itemtype")), "schema.org/product") {
			found = x
			return false
		}
		return true
	})
	return found
}

func microProp(root *html.Node, prop string) string {
	var out string
	walk(root, func(n *html.Node) bool {
		if out != "" {
			return false
		}
		if n.Type != html.ElementNode || !strings.EqualFold(attr(n, "itemprop"), prop) {
			return true
		}
		switch n.Data {
		case "meta":
			out = strings.TrimSpace(attr(n, "content"))
		case "img":
			out = strings.TrimSpace(attr(n, "src"))
		case "a", "link":
			out = strings.TrimSpace(attr(n, "href"))
		case "time":
			out = strings.TrimSpace(attr(n, "datetime"))
		default:
			out = textContent(n)
		}
		return false
	})
	return out
}

// ---------------------------------------------------------------- OpenGraph --

func (b *builder) fromOpenGraph() {
	applied := false
	if t := b.p.Meta("og:title", "twitter:title"); t != "" {
		before := b.prod.Title
		b.setTitle(t)
		applied = applied || b.prod.Title != before
	}
	if d := b.p.Meta("og:description", "twitter:description", "description"); d != "" {
		before := b.prod.Description
		b.setDescription(d)
		applied = applied || b.prod.Description != before
	}
	for _, img := range b.p.MetaAll("og:image", "og:image:secure_url", "twitter:image") {
		before := len(b.prod.Images)
		b.addImage(img, "")
		applied = applied || len(b.prod.Images) != before
	}
	price := b.p.Meta("product:price:amount", "og:price:amount", "product:sale_price:amount")
	if price != "" {
		if f, _, ok := catalog.ParsePrice(price); ok {
			before := b.prod.Price
			b.setPrice(&f, b.p.Meta("product:price:currency", "og:price:currency"))
			applied = applied || (before == nil && b.prod.Price != nil)
		}
	}
	if cur := b.p.Meta("product:price:currency", "og:price:currency"); cur != "" && b.prod.Currency == "" {
		b.prod.Currency = strings.ToUpper(cur)
	}
	if brand := b.p.Meta("product:brand", "og:brand"); brand != "" {
		b.prod.Brand = brand
		applied = true
	}
	if cat := b.p.Meta("product:category"); cat != "" {
		b.prod.Category = cat
		applied = true
	}
	if av := b.p.Meta("product:availability", "og:availability"); av != "" {
		b.applyAvailability(av)
		applied = true
	}
	if applied {
		b.addMethod("opengraph")
	}
}

func (b *builder) applyAvailability(v string) {
	v = strings.ToLower(v)
	switch {
	case strings.Contains(v, "outofstock"), strings.Contains(v, "out_of_stock"), strings.Contains(v, "soldout"), strings.Contains(v, "discontinued"):
		b.prod.StockStatus = "out_of_stock"
		b.setStockInt(0)
	case strings.Contains(v, "preorder"), strings.Contains(v, "presale"):
		b.prod.StockStatus = "preorder"
	case strings.Contains(v, "backorder"):
		b.prod.StockStatus = "backorder"
	case strings.Contains(v, "instock"), strings.Contains(v, "in_stock"), strings.Contains(v, "available"):
		if b.prod.StockStatus == "" {
			b.prod.StockStatus = "in_stock"
		}
	}
}

func (b *builder) setStockInt(v int) {
	if b.prod.Stock == nil {
		b.prod.Stock = &v
	}
}

// -------------------------------------------------------------------- DOM ---

var (
	priceCandidate = regexp.MustCompile(`(?i)(^|[\s_-])(price|harga)([\s_-]|$)`)
	priceExclude   = regexp.MustCompile(`(?i)(old|original|strike|compare|list|cross|discount|installment|shipping|ongkir)`)
)

func (b *builder) fromDOM() {
	if b.prod.Title == "" || len(b.prod.Title) < 3 {
		for _, sel := range []string{"h1", "[itemprop=name]", "#product-title", ".product-title"} {
			if v := b.p.SelectText(sel); len(v) >= 3 && len(v) <= 500 {
				b.setTitle(v)
				if b.prod.Title != "" {
					break
				}
			}
		}
	}
	if b.prod.Price == nil {
		b.priceFromDOM()
	}
	if b.prod.Description == "" {
		for _, sel := range []string{"#description", ".product-description", "[class*=description]", "[id*=description]", "article"} {
			if v := b.p.SelectText(sel); len(v) >= 30 {
				b.setDescription(v)
				break
			}
		}
	}
	if len(b.prod.Images) == 0 {
		b.imagesFromDOM()
	}
	if b.prod.Brand == "" {
		for _, sel := range []string{"[itemprop=brand]", "[class*=brand]", "[id*=brand]"} {
			if v := b.p.SelectText(sel); v != "" && len(v) <= 190 {
				b.prod.Brand = v
				break
			}
		}
	}
	if b.prod.Category == "" {
		for _, sel := range []string{"nav[aria-label*=breadcrumb] a", "[class*=breadcrumb] a", "[class*=breadcrumb] span"} {
			nodes := b.p.Select(sel)
			if len(nodes) > 0 {
				parts := make([]string, 0, len(nodes))
				for _, n := range nodes {
					if t := textContent(n); t != "" && t != ">" && t != "/" {
						parts = append(parts, t)
					}
				}
				if len(parts) > 0 {
					b.prod.Category = strings.Join(parts, " > ")
				}
				break
			}
		}
	}
	if b.prod.SellerName == "" {
		for _, sel := range []string{"[itemprop=seller]", "[class*=seller]", "[class*=store-name]", "[class*=shop-name]"} {
			if v := b.p.SelectText(sel); v != "" && len(v) <= 190 {
				b.prod.SellerName = v
				break
			}
		}
	}
	if b.prod.SKU == "" {
		if v := b.p.SelectAttr("meta[itemprop=sku]", "content"); v != "" {
			b.prod.SKU = v
		}
	}
	b.attributesFromDOM()
	b.ratingFromDOM()
	b.badgesFromDOM()
	b.stockFromText()
	b.addMethod("dom")
}

func (b *builder) priceFromDOM() {
	var best string
	for _, n := range b.p.Select(`[itemprop=price], [data-testid*=price], [data-price], [class*=price], [id*=price], meta[property="product:price:amount"]`) {
		if n.Type == html.ElementNode && n.Data == "meta" {
			if v := attr(n, "content"); v != "" {
				best = v
			}
			continue
		}
		cls := attr(n, "class")
		if priceExclude.MatchString(cls) {
			continue
		}
		raw := attr(n, "data-price")
		if raw == "" {
			raw = attr(n, "content")
		}
		if raw == "" {
			raw = textContent(n)
		}
		if len(raw) > 120 {
			continue
		}
		if f, cur, ok := catalog.ParsePrice(raw); ok && f > 0 {
			b.setPrice(&f, cur)
			best = raw
			break
		}
	}
	if b.prod.Price == nil {
		// Indexed selectors (has-text not supported by cascadia), fall back to
		// scanning every element whose class mentions price.
		walk(b.p.Doc, func(n *html.Node) bool {
			if b.prod.Price != nil {
				return false
			}
			if n.Type != html.ElementNode {
				return true
			}
			marker := attr(n, "class") + " " + attr(n, "data-testid") + " " + attr(n, "id")
			if !priceCandidate.MatchString(marker) || priceExclude.MatchString(marker) {
				return true
			}
			t := textContent(n)
			if len(t) == 0 || len(t) > 120 {
				return true
			}
			if f, cur, ok := catalog.ParsePrice(t); ok && f > 0 {
				b.setPrice(&f, cur)
			}
			return true
		})
	}
	// Original price: strikethrough or "original" markers.
	for _, n := range b.p.Select("del, s, strike, [class*=old-price], [class*=original-price], [class*=compare-price], [class*=price-before]") {
		t := textContent(n)
		if f, _, ok := catalog.ParsePrice(t); ok && f > 0 {
			b.setOriginal(&f)
			break
		}
	}
	_ = best
}

func (b *builder) imagesFromDOM() {
	seen := map[string]bool{}
	walk(b.p.Doc, func(n *html.Node) bool {
		if len(b.prod.Images) >= 30 {
			return false
		}
		if n.Type != html.ElementNode || n.Data != "img" {
			return true
		}
		if w, _ := strconv.Atoi(attr(n, "width")); w > 0 && w < 80 {
			return true
		}
		if h, _ := strconv.Atoi(attr(n, "height")); h > 0 && h < 80 {
			return true
		}
		for _, key := range []string{"data-zoom-image", "data-large-image", "data-original", "data-src", "data-lazy-src", "src"} {
			if v := attr(n, key); v != "" {
				if !seen[v] {
					seen[v] = true
					b.addImage(v, attr(n, "alt"))
				}
				break
			}
		}
		if srcset := attr(n, "srcset"); srcset != "" {
			best := ""
			for _, part := range strings.Split(srcset, ",") {
				fields := strings.Fields(strings.TrimSpace(part))
				if len(fields) >= 1 {
					best = fields[0]
				}
			}
			if best != "" && !seen[best] {
				seen[best] = true
				b.addImage(best, attr(n, "alt"))
			}
		}
		return true
	})
}

var attrRowMarkers = []string{"spesifikasi", "specification", "attribute", "detail", "informasi"}

func (b *builder) attributesFromDOM() {
	for _, n := range b.p.Select("table tr") {
		cells := collectChildrenByTag(n, "td", "th")
		if len(cells) < 2 {
			continue
		}
		k := textContent(cells[0])
		v := textContent(cells[1])
		if k != "" && v != "" && len(k) <= 60 && len(v) <= 500 {
			b.addAttr(strings.TrimSuffix(k, ":"), v)
		}
	}
	for _, n := range b.p.Select("dl") {
		var pending string
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.Data == "dt" {
				pending = textContent(c)
			} else if c.Data == "dd" && pending != "" {
				b.addAttr(strings.TrimSuffix(pending, ":"), textContent(c))
				pending = ""
			}
		}
	}
	for _, n := range b.p.Select("[class*=spec] li, [class*=attribute] li") {
		if parts := strings.SplitN(textContent(n), ":", 2); len(parts) == 2 {
			b.addAttr(parts[0], parts[1])
		}
	}
	for _, n := range b.p.Select("table") {
		marker := strings.ToLower(attr(n, "class") + " " + attr(n, "id"))
		_ = marker
	}
}

var (
	ratingRe   = regexp.MustCompile(`(?i)\b([0-5](?:[.,][0-9]))\s*(?:/\s*5|dari\s*5|of\s*5|bintang|\x{2605})`)
	reviewRe   = regexp.MustCompile(`(?i)([0-9][0-9.,\s]*(?:rb|jt|k|m)?)\s*(?:ulasan|review|penilaian|ratings?)`)
	reviewBare = regexp.MustCompile(`(?i)\((\d[\d.,\s]*)\)`)
	soldRe     = regexp.MustCompile(`(?i)([0-9][0-9.,\s]*(?:rb|jt|k|m)?)\s*(?:terjual|sold|terlaris)`)
	stockOutRe = regexp.MustCompile(`(?i)(stok\s*habis|habis|out\s*of\s*stock|sold\s*out|tidak\s*tersedia|unavailable)`)
	stockInRe  = regexp.MustCompile(`(?i)(stok\s*tersedia|in\s*stock|tersedia|ready\s*stock)`)
)

func (b *builder) ratingFromDOM() {
	if b.prod.Rating != nil {
		return
	}
	text := b.p.Text()
	if m := ratingRe.FindStringSubmatch(text); len(m) == 2 {
		if f, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64); err == nil && f > 0 && f <= 5 {
			b.prod.Rating = &f
		}
	}
}

func (b *builder) badgesFromDOM() {
	text := b.p.Text()
	if b.prod.ReviewCount == nil {
		if m := reviewRe.FindStringSubmatch(text); len(m) == 2 {
			if n := parseCount(m[0]); n != nil {
				b.prod.ReviewCount = n
			}
		}
	}
	if b.prod.SoldCount == nil {
		if m := soldRe.FindStringSubmatch(text); len(m) == 2 {
			if n := parseCount(m[0]); n != nil {
				b.prod.SoldCount = n
			}
		}
	}
}

func (b *builder) stockFromText() {
	if b.prod.StockStatus != "" || b.prod.Stock != nil {
		return
	}
	text := b.p.Text()
	if stockOutRe.MatchString(text) {
		b.prod.StockStatus = "out_of_stock"
		zero := 0
		b.prod.Stock = &zero
		return
	}
	if stockInRe.MatchString(text) {
		b.prod.StockStatus = "in_stock"
	}
}

// ------------------------------------------------------------------ utils ---

func collectChildrenByTag(n *html.Node, tags ...string) []*html.Node {
	want := map[string]bool{}
	for _, t := range tags {
		want[t] = true
	}
	var out []*html.Node
	walk(n, func(x *html.Node) bool {
		if x != n && x.Type == html.ElementNode && want[x.Data] {
			out = append(out, x)
			return false
		}
		return true
	})
	return out
}

func applyStockText(p *domain.Product, v string) {
	lower := strings.ToLower(v)
	switch {
	case stockOutRe.MatchString(lower):
		p.StockStatus = "out_of_stock"
		zero := 0
		p.Stock = &zero
	case stockInRe.MatchString(lower):
		p.StockStatus = "in_stock"
	}
}

func firstInt(s string) *int {
	if n := parseCount(s); n != nil {
		return n
	}
	return nil
}

func parseCount(s string) *int {
	s = strings.ToLower(strings.TrimSpace(s))
	mult := 1.0
	if strings.Contains(s, "rb") || strings.Contains(s, "k") {
		mult = 1000
	}
	if strings.Contains(s, "jt") || strings.Contains(s, "m") && !strings.Contains(s, "k") {
		mult = 1000000
	}
	cleaned := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '.' || r == ',' {
			return r
		}
		return -1
	}, s)
	cleaned = strings.Trim(cleaned, ".,")
	if cleaned == "" {
		return nil
	}
	var f float64
	var err error
	if mult > 1 {
		// "1.2rb" / "1,2jt" carry a decimal fraction, not thousands separators.
		cleaned = strings.ReplaceAll(cleaned, ",", ".")
		if strings.Count(cleaned, ".") > 1 {
			cleaned = strings.ReplaceAll(cleaned, ".", "")
		}
		f, err = strconv.ParseFloat(cleaned, 64)
	} else {
		cleaned = strings.ReplaceAll(cleaned, ".", "")
		cleaned = strings.ReplaceAll(cleaned, ",", "")
		f, err = strconv.ParseFloat(cleaned, 64)
	}
	if err != nil {
		return nil
	}
	n := int(f * mult)
	if n < 0 {
		return nil
	}
	return &n
}

func clean(s string) string { return normalizeSpace(s) }

var tagRe = regexp.MustCompile(`<[^>]+>`)

func stripHTML(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	var b strings.Builder
	inSpace := false
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func pricePointer(f float64) *float64 { return &f }
