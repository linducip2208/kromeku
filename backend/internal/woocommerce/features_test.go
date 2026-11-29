package woocommerce

import (
	"database/sql"
	"encoding/json"
	"testing"
)

func TestApplyPriceRuleMarkupAndRounding(t *testing.T) {
	store := &Store{PriceMarkupPct: 20, PriceRounding: 1000}
	if got := applyPriceRule(10000, store); got != 12000 {
		t.Fatalf("applyPriceRule = %v, want 12000", got)
	}
	if got := applyPriceRule(10450, store); got != 13000 {
		t.Fatalf("rounded price = %v, want 13000", got)
	}
	regular, sale := storePrices(80000, floatPtr(100000), &Store{PriceMarkupPct: 10, PriceRounding: 1000})
	if regular != 110000 || sale == nil || *sale != 88000 {
		t.Fatalf("storePrices = %v/%v", regular, sale)
	}
	regular, sale = storePrices(10000, floatPtr(10000), store)
	if regular != 12000 || sale != nil {
		t.Fatalf("equal prices should have no sale: %v/%v", regular, sale)
	}
}

func TestPriceRuleValidation(t *testing.T) {
	if err := validateMarkup(-91); err == nil {
		t.Fatal("markup below -90 should fail")
	}
	if err := validateMarkup(1001); err == nil {
		t.Fatal("markup above 1000 should fail")
	}
	if err := validateRounding(123); err == nil {
		t.Fatal("unsupported rounding should fail")
	}
	if err := validateRounding(1000); err != nil {
		t.Fatalf("1000 rounding should be valid: %v", err)
	}
}

func TestBuildPayloadVariableProduct(t *testing.T) {
	product := &productRow{Title: "Kaos", Description: "desc", SKU: "PARENT", Price: sql.NullFloat64{Float64: 50000, Valid: true}}
	variants := []variantRow{
		{External: "v1", Price: sql.NullFloat64{Float64: 50000, Valid: true}, Stock: sql.NullInt64{Int64: 3, Valid: true},
			Attrs: map[string]string{"Warna": "Hitam", "Ukuran": "M"}},
		{External: "v2", Price: sql.NullFloat64{Float64: 55000, Valid: true}, Stock: sql.NullInt64{Int64: 2, Valid: true},
			Attrs: map[string]string{"Warna": "Putih", "Ukuran": "L"}},
	}
	if !variableReady(variants) {
		t.Fatal("variants should be ready")
	}
	payload := buildPayload(product, nil, 9, true, "draft", &Store{}, false, variants)
	if payload["type"] != "variable" {
		t.Fatalf("type = %v", payload["type"])
	}
	if _, exists := payload["regular_price"]; exists {
		t.Fatal("variable parent must not send regular_price")
	}
	if _, exists := payload["sku"]; exists {
		t.Fatal("variable parent must not send a parent SKU")
	}
	attrs, ok := payload["attributes"].([]map[string]any)
	if !ok || len(attrs) != 2 {
		t.Fatalf("unexpected attributes: %v", payload["attributes"])
	}
	var colourOptions []string
	for _, attr := range attrs {
		if attr["name"] == "Warna" {
			colourOptions, _ = attr["options"].([]string)
		}
	}
	if len(colourOptions) != 2 || colourOptions[0] != "Hitam" {
		t.Fatalf("unexpected colour options: %v", colourOptions)
	}
}

func TestVariationPayload(t *testing.T) {
	parent := &productRow{Title: "Kaos"}
	v := variantRow{
		External: "v1", SKU: "KAOS-M", Price: sql.NullFloat64{Float64: 50000, Valid: true},
		Original: sql.NullFloat64{Float64: 60000, Valid: true}, Stock: sql.NullInt64{Int64: 4, Valid: true},
		Attrs: map[string]string{"Warna": "Hitam"},
	}
	payload := variationPayload(v, parent, &Store{}, false)
	if payload["regular_price"] != "60000.00" || payload["sale_price"] != "50000.00" {
		t.Fatalf("unexpected prices: %v / %v", payload["regular_price"], payload["sale_price"])
	}
	if payload["stock_quantity"] != int64(4) {
		t.Fatalf("stock = %v", payload["stock_quantity"])
	}
	attrs := payload["attributes"].([]map[string]any)
	if len(attrs) != 1 || attrs[0]["option"] != "Hitam" {
		t.Fatalf("unexpected variation attributes: %v", attrs)
	}
	json.Marshal(payload) // ensure payload stays JSON-encodable
}

func TestVariantKeyAndMap(t *testing.T) {
	if key := variantKey(variantRow{External: "abc"}, 0); key != "ext:abc" {
		t.Fatalf("key = %q", key)
	}
	if key := variantKey(variantRow{SKU: "SKU-1"}, 0); key != "sku:SKU-1" {
		t.Fatalf("key = %q", key)
	}
	if key := variantKey(variantRow{}, 3); key != "row:3" {
		t.Fatalf("key = %q", key)
	}
	encoded := encodeVariationMap(map[string]int64{"ext:1": 10})
	raw, ok := encoded.(string)
	if !ok {
		t.Fatalf("encoded map type = %T", encoded)
	}
	parsed := parseVariationMap([]byte(raw))
	if parsed["ext:1"] != 10 {
		t.Fatalf("parsed map = %v", parsed)
	}
}

func TestSuggestionScore(t *testing.T) {
	if score := suggestionScore("Women Dresses", "Dresses"); score <= 0 {
		t.Fatalf("expected a positive score, got %v", score)
	}
	if score := suggestionScore("Elektronik", "Fashion"); score != 0 {
		t.Fatalf("unrelated categories should score 0, got %v", score)
	}
}

func TestVariableReadyFallsBackWithoutAttributes(t *testing.T) {
	if variableReady([]variantRow{{Title: "A"}, {Title: "B"}}) {
		t.Fatal("variants without attributes must not be published as variable")
	}
	if variableReady([]variantRow{{Attrs: map[string]string{"Size": "M"}}}) {
		t.Fatal("a single variant is not a variable product")
	}
}

func floatPtr(v float64) *float64 { return &v }
