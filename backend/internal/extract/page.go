// Package extract provides reusable, dependency-light HTML extraction
// primitives: JSON-LD, Open Graph, microdata, embedded JSON and DOM heuristics.
// It never executes page JavaScript and never calls private endpoints.
package extract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

var ErrEmptyDocument = errors.New("empty HTML document")

type Page struct {
	URL  *url.URL
	Doc  *html.Node
	HTML string
}

// Parse decodes and parses HTML, honoring the declared charset.
func Parse(body []byte, contentType string, pageURL *url.URL) (*Page, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, ErrEmptyDocument
	}
	reader, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		reader = bytes.NewReader(body)
	}
	doc, err := html.Parse(reader)
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}
	return &Page{URL: pageURL, Doc: doc, HTML: string(body)}, nil
}

// Text returns normalized visible text of the document body.
func (p *Page) Text() string {
	if p.Doc == nil {
		return ""
	}
	var b strings.Builder
	walk(p.Doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript" || n.Data == "template") {
			return false
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		return true
	})
	return normalizeSpace(b.String())
}

// Title returns <title> content.
func (p *Page) Title() string {
	if p.Doc == nil {
		return ""
	}
	var title string
	walk(p.Doc, func(n *html.Node) bool {
		if title != "" {
			return false
		}
		if n.Type == html.ElementNode && n.Data == "title" {
			title = textContent(n)
			return false
		}
		return true
	})
	return normalizeSpace(title)
}

// Meta returns the first meta value for a property/name, case-insensitively.
func (p *Page) Meta(keys ...string) string {
	vals := p.MetaAll(keys...)
	if len(vals) > 0 {
		return vals[0]
	}
	return ""
}

// MetaAll returns every meta content value matching the given keys, in order.
func (p *Page) MetaAll(keys ...string) []string {
	if p.Doc == nil {
		return nil
	}
	want := map[string]bool{}
	for _, k := range keys {
		want[strings.ToLower(k)] = true
	}
	var out []string
	walk(p.Doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "meta" {
			return true
		}
		var key, content string
		for _, a := range n.Attr {
			switch strings.ToLower(a.Key) {
			case "property", "name", "itemprop", "http-equiv":
				if key == "" {
					key = strings.ToLower(strings.TrimSpace(a.Val))
				}
			case "content":
				content = a.Val
			}
		}
		if key != "" && want[key] && strings.TrimSpace(content) != "" {
			out = append(out, strings.TrimSpace(content))
		}
		return true
	})
	return out
}

// Link returns href of the first <link rel=...> matching any rel token.
func (p *Page) Link(rels ...string) string {
	if p.Doc == nil {
		return ""
	}
	want := map[string]bool{}
	for _, r := range rels {
		want[strings.ToLower(r)] = true
	}
	var out string
	walk(p.Doc, func(n *html.Node) bool {
		if out != "" || n.Type != html.ElementNode || n.Data != "link" {
			return out == ""
		}
		rel := strings.ToLower(attr(n, "rel"))
		href := attr(n, "href")
		for token := range want {
			if strings.Contains(rel, token) && href != "" {
				out = href
				break
			}
		}
		return out == ""
	})
	return out
}

// Select runs a CSS selector (cascadia syntax) against the document.
func (p *Page) Select(selector string) []*html.Node {
	if p.Doc == nil || strings.TrimSpace(selector) == "" {
		return nil
	}
	sel, err := cascadia.Compile(strings.TrimSpace(selector))
	if err != nil {
		return nil
	}
	return cascadia.QueryAll(p.Doc, sel)
}

// SelectText returns normalized text of the first match.
func (p *Page) SelectText(selector string) string {
	for _, n := range p.Select(selector) {
		if t := textContent(n); t != "" {
			return t
		}
	}
	return ""
}

// SelectAttr returns an attribute of the first match that has a non-empty value.
func (p *Page) SelectAttr(selector, name string) string {
	for _, n := range p.Select(selector) {
		if v := strings.TrimSpace(attr(n, name)); v != "" {
			return v
		}
	}
	return ""
}

// Scripts returns the text of all scripts matching a type (or all when empty).
func (p *Page) Scripts(typ, idPrefix string) []string {
	var out []string
	walk(p.Doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "script" {
			return true
		}
		if typ != "" && !strings.EqualFold(attr(n, "type"), typ) {
			return true
		}
		if idPrefix != "" && !strings.HasPrefix(attr(n, "id"), idPrefix) {
			return true
		}
		out = append(out, textContent(n))
		return true
	})
	return out
}

// JSONIslands returns application/json script bodies, excluding Shopify
// per-product variant payloads which are handled by the Shopify adapter.
func (p *Page) JSONIslands() []string {
	var out []string
	walk(p.Doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "script" {
			return true
		}
		if !strings.EqualFold(attr(n, "type"), "application/json") {
			return true
		}
		if strings.HasPrefix(attr(n, "id"), "ProductJson") {
			return true
		}
		out = append(out, textContent(n))
		return true
	})
	return out
}

// JSONLD returns every parsed application/ld+json document.
func (p *Page) JSONLD() []any {
	var out []any
	for _, raw := range p.Scripts("application/ld+json", "") {
		raw = strings.TrimSpace(raw)
		raw = strings.TrimPrefix(raw, "<!--")
		raw = strings.TrimSuffix(raw, "-->")
		if raw == "" {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// Abs resolves a possibly relative URL against the page location.
func (p *Page) Abs(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	// Data and javascript URLs are never useful for persisted products.
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "javascript:") ||
		strings.HasPrefix(lower, "blob:") || strings.HasPrefix(lower, "about:") {
		return ""
	}
	if p.URL == nil {
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return ref
		}
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	return p.URL.ResolveReference(u).String()
}

// ---------------------------------------------------------------- helpers ---

func walk(n *html.Node, fn func(*html.Node) bool) {
	if n == nil || !fn(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, key, value string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) && strings.EqualFold(strings.TrimSpace(a.Val), value) {
			return true
		}
	}
	return false
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var rec func(x *html.Node, root bool)
	rec = func(x *html.Node, root bool) {
		if !root && x.Type == html.ElementNode && (x.Data == "script" || x.Data == "style" || x.Data == "template") {
			return
		}
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
			b.WriteByte(' ')
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			rec(c, false)
		}
	}
	rec(n, true)
	return normalizeSpace(b.String())
}

var spaceRe = regexp.MustCompile(`\s+`)

func normalizeSpace(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\u200b", "")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ------------------------------------------------------------------ JSON ----

// WalkJSON visits every JSON object up to depth and node limits.
func WalkJSON(v any, fn func(map[string]any)) {
	count := 0
	var rec func(any, int)
	rec = func(x any, depth int) {
		if count > 50000 || depth > 32 {
			return
		}
		switch t := x.(type) {
		case map[string]any:
			count++
			fn(t)
			for _, vv := range t {
				rec(vv, depth+1)
			}
		case []any:
			for _, vv := range t {
				rec(vv, depth+1)
			}
		}
	}
	rec(v, 0)
}

// FindObjects returns objects where keep(obj) is true.
func FindObjects(v any, keep func(map[string]any) bool) []map[string]any {
	var out []map[string]any
	WalkJSON(v, func(m map[string]any) {
		if keep(m) {
			out = append(out, m)
			if len(out) >= 200 {
				return
			}
		}
	})
	return out
}

// Str reads a string-like value from a JSON object case-insensitively.
func Str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		for mk, v := range m {
			if !strings.EqualFold(mk, k) {
				continue
			}
			switch t := v.(type) {
			case string:
				if s := strings.TrimSpace(t); s != "" {
					return s
				}
			case json.Number:
				return t.String()
			case float64:
				return strconv.FormatFloat(t, 'f', -1, 64)
			case int:
				return strconv.Itoa(t)
			}
		}
	}
	return ""
}

// Num reads a numeric value from a JSON object case-insensitively.
func Num(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		for mk, v := range m {
			if !strings.EqualFold(mk, k) {
				continue
			}
			switch t := v.(type) {
			case json.Number:
				f, err := t.Float64()
				return f, err == nil
			case float64:
				return t, true
			case int:
				return float64(t), true
			case string:
				if f, _, ok := parseNumberLoose(t); ok {
					return f, true
				}
			}
		}
	}
	return 0, false
}

func Obj(m map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		for mk, v := range m {
			if strings.EqualFold(mk, k) {
				switch t := v.(type) {
				case map[string]any:
					return t
				case []any:
					if len(t) > 0 {
						if o, ok := t[0].(map[string]any); ok {
							return o
						}
					}
				}
			}
		}
	}
	return nil
}

func Arr(m map[string]any, keys ...string) []any {
	for _, k := range keys {
		for mk, v := range m {
			if strings.EqualFold(mk, k) {
				if t, ok := v.([]any); ok {
					return t
				}
			}
		}
	}
	return nil
}

// TypeOf returns the flattened @type values of a JSON-LD node.
func TypeOf(m map[string]any) []string {
	var out []string
	switch t := m["@type"].(type) {
	case string:
		out = append(out, t)
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func HasType(m map[string]any, want string) bool {
	for _, t := range TypeOf(m) {
		if strings.EqualFold(t, want) || strings.HasSuffix(strings.ToLower(t), strings.ToLower(want)) {
			return true
		}
	}
	return false
}

var numberLooseRe = regexp.MustCompile(`-?[0-9][0-9.,\s']*`)

func parseNumberLoose(s string) (float64, string, bool) {
	m := numberLooseRe.FindString(s)
	if m == "" {
		return 0, "", false
	}
	cur := ""
	if idx := strings.Index(s, m); idx >= 0 {
		cur = strings.TrimSpace(s[:idx])
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.ReplaceAll(m, ",", ""), " ", ""), 64)
	if err != nil {
		return 0, cur, false
	}
	return f, cur, true
}

// JSONBlob decodes a script body, tolerating leading assignments such as
// `window.__INITIAL_STATE__ = {...};`.
func JSONBlob(raw string) (any, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	start := strings.IndexAny(raw, "{[")
	if start < 0 {
		return nil, false
	}
	raw = raw[start:]
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}

// ReadLimited reads at most n bytes and reports whether truncation occurred.
func ReadLimited(r io.Reader, n int64) ([]byte, bool, error) {
	b, err := io.ReadAll(io.LimitReader(r, n+1))
	if err != nil {
		return nil, false, err
	}
	return b, int64(len(b)) > n, nil
}
