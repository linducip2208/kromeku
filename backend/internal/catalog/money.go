package catalog

import (
	"regexp"
	"strconv"
	"strings"
)

var zeroDecimal = map[string]bool{
	"IDR": true, "VND": true, "KRW": true, "JPY": true, "CLP": true,
	"ISK": true, "PYG": true, "UGX": true, "RWF": true, "XAF": true,
	"XOF": true, "XPF": true, "KMF": true, "GNF": true, "MGA": true,
}

var currencySymbols = map[string]string{
	"Rp": "IDR", "IDR": "IDR", "US$": "USD", "$": "USD", "USD": "USD",
	"€": "EUR", "EUR": "EUR", "£": "GBP", "GBP": "GBP", "S$": "SGD", "SGD": "SGD",
	"RM": "MYR", "MYR": "MYR", "฿": "THB", "THB": "THB", "₱": "PHP", "PHP": "PHP",
	"₫": "VND", "VND": "VND", "đ": "VND", "¥": "JPY", "JPY": "JPY", "CNY": "CNY",
	"₹": "INR", "INR": "INR", "₩": "KRW", "KRW": "KRW", "R$": "BRL", "BRL": "BRL",
	"₺": "TRY", "TRY": "TRY", "AED": "AED", "SAR": "SAR", "A$": "AUD", "AUD": "AUD",
	"C$": "CAD", "CAD": "CAD", "CHF": "CHF", "HKD": "HKD", "NT$": "TWD", "TWD": "TWD",
}

var numRe = regexp.MustCompile(`[0-9][0-9.,\s'\x{00A0}\x{202F}]*`)
var currencyCodeRe = regexp.MustCompile(`\b([A-Z]{3})\b`)

// ParsePrice extracts an amount and currency from marketplace price strings such
// as "Rp 1.234.567", "$19.99", "1.234,56 €" or "Rp1.299.000 - Rp1.500.000".
// When a range is supplied, the first (lowest) price is used.
func ParsePrice(raw string) (float64, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, "", false
	}
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\u202f", " ")
	s = strings.ReplaceAll(s, "_", "")
	currency := detectCurrency(s)
	// Range: "Rp 10.000 - Rp 20.000" -> only parse the first number.
	if idx := strings.IndexAny(s, "~"); idx > 0 {
		s = s[:idx]
	}
	matches := numRe.FindAllString(s, -1)
	if len(matches) == 0 {
		return 0, currency, false
	}
	// The first numeric group is the price; later groups are usually original
	// prices, installment terms or stock counters.
	num := strings.TrimSpace(matches[0])
	if strings.Contains(s, "-") {
		if i := strings.Index(s, "-"); i > 0 && i < strings.Index(s, num) {
			num = strings.TrimSpace(s[i+1:])
			if m := numRe.FindString(num); m != "" {
				num = m
			}
		}
	}
	val, ok := parseNumeric(num, currency)
	if !ok {
		return 0, currency, false
	}
	return val, currency, true
}

func detectCurrency(s string) string {
	// Explicit ISO codes win (but avoid matching words in descriptions).
	if m := currencyCodeRe.FindStringSubmatch(s); len(m) == 2 {
		if _, ok := currencySymbols[m[1]]; ok {
			return m[1]
		}
		for code := range zeroDecimal {
			if m[1] == code {
				return code
			}
		}
	}
	type symbolHit struct {
		sym string
		idx int
	}
	best := symbolHit{idx: -1}
	for sym := range currencySymbols {
		if idx := strings.Index(s, sym); idx >= 0 {
			// Prefer the longest symbol at the earliest position.
			if best.idx == -1 || idx < best.idx || (idx == best.idx && len(sym) > len(best.sym)) {
				best = symbolHit{sym: sym, idx: idx}
			}
		}
	}
	if best.idx >= 0 {
		return currencySymbols[best.sym]
	}
	if strings.ContainsAny(s, "0123456789") {
		// No explicit marker: IDR is the platform's dominant default.
		return ""
	}
	return ""
}

func parseNumeric(num, currency string) (float64, bool) {
	num = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '.' || r == ',' || r == '\'' {
			return r
		}
		return -1
	}, num)
	num = strings.Trim(num, ".,'")
	if num == "" {
		return 0, false
	}
	lastDot := strings.LastIndex(num, ".")
	lastComma := strings.LastIndex(num, ",")
	var normalized string
	switch {
	case lastDot >= 0 && lastComma >= 0:
		decIdx := lastDot
		if lastComma > lastDot {
			decIdx = lastComma
		}
		intPart := strings.NewReplacer(".", "", ",", "").Replace(num[:decIdx])
		fracPart := num[decIdx+1:]
		normalized = intPart + "." + fracPart
	case lastDot >= 0, lastComma >= 0:
		sep := "."
		if lastComma >= 0 {
			sep = ","
		}
		after := num[strings.LastIndex(num, sep)+1:]
		count := strings.Count(num, sep)
		digitsBefore := len(num) - len(after) - 1
		isThousands := false
		if count > 1 {
			isThousands = true
		} else if len(after) == 3 && digitsBefore <= 3 {
			// "1.234" / "12.345" / "123.456" are thousands separators in
			// commerce contexts; three-decimal prices are rare.
			isThousands = true
		} else if len(after) > 3 {
			isThousands = true
		}
		if isThousands {
			normalized = strings.ReplaceAll(num, sep, "")
		} else {
			normalized = strings.ReplaceAll(num, sep, "")
			if len(after) > 0 {
				normalized = strings.TrimSuffix(normalized, after) + "." + after
			}
		}
	default:
		normalized = num
	}
	v, err := strconv.ParseFloat(normalized, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// NormalizeCurrency returns an upper-case ISO code, falling back to the plan
// currency when detection failed.
func NormalizeCurrency(cur string, price *float64) string {
	cur = strings.ToUpper(strings.TrimSpace(cur))
	if len(cur) == 3 {
		return cur
	}
	if cur == "" {
		return "IDR"
	}
	return "IDR"
}

// roundCurrency rounds to the minor unit of the currency (0 for IDR/JPY/VND).
func roundCurrency(v float64, currency string) float64 {
	if zeroDecimal[strings.ToUpper(currency)] {
		return float64(int64(v + 0.5))
	}
	return float64(int64(v*100+0.5)) / 100
}

// FormatMoney renders an amount for display/exports.
func FormatMoney(v float64, currency string) string {
	if zeroDecimal[strings.ToUpper(currency)] {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}
