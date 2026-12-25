package budget

import (
	"strings"
	"testing"
	"time"
)

const example = `# the shop
first-party shop.example *.Shop.example.
third-party fonts.example
max-load 3s          # on a phone
max-weight 1.5MB
max-requests 60
max-image 300KB
min-cache 30d
max-depth 3
`

func load(t *testing.T, s string) *Budget {
	t.Helper()
	b, err := Load(strings.NewReader(s), "x.budget")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLoad(t *testing.T) {
	b := load(t, example)
	if b.MaxLoad != 3*time.Second || b.MaxWeight != 1_500_000 || b.MaxRequests != 60 || b.MaxImage != 300_000 || b.MaxScript != 0 {
		t.Errorf("%+v", b)
	}
	if !b.First("www.shop.example") || !b.First("SHOP.example") || b.First("notshop.example") || !b.Allowed("fonts.example") || b.Allowed("a.fonts.example") {
		t.Error("hosts matched wrongly")
	}
	lim := b.Thresholds()
	if lim.MinCache != 30*24*time.Hour || lim.MaxDepth != 3 || lim.MaxWait != DefaultMaxWait {
		t.Errorf("%+v", lim)
	}
}

func TestNilBudget(t *testing.T) {
	var b *Budget
	if b.NamesFirst() || b.NamesThird() || b.First("a") || b.Allowed("a") || b.Thresholds().HeavyImage != DefaultHeavyImage {
		t.Error("a nil budget has only defaults")
	}
}

func TestLoadErrors(t *testing.T) {
	for in, want := range map[string]string{
		"max-load":                     "x.budget:1: max-load needs a value",
		"\nmax-lod 3s":                 `x.budget:2: unknown statement "max-lod"`,
		"max-load 3s 4s":               "takes one value",
		"max-load 3s\nmax-load 4s":     "x.budget:2: max-load is set twice",
		"max-load soon":                "not a duration",
		"max-load -3s":                 "above 0",
		"min-cache 9999d":              "ten years",
		"max-weight 3":                 "not a size",
		"max-weight NaNMB":             "not a size",
		"max-weight -1KB":              "not a size",
		"max-requests 0":               "not a number above 0",
		"first-party a*b":              "not a host name",
		"first-party https://a":        "not a host name",
		strings.Repeat("a", maxLine+1): "x.budget:1:",
	} {
		if _, err := Load(strings.NewReader(in), "x.budget"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40q: have %v, want %s", in, err, want)
		}
	}
}
