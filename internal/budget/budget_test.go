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

func TestFormatReadsBack(t *testing.T) {
	b := load(t, example+"max-wait 1m30s\nheavy-image 1234B\nmax-queue 2h\n")
	var one, two strings.Builder
	if err := Format(&one, b, "note\nmore"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(one.String(), "# note\n# more\nfirst-party shop.example *.shop.example\n") {
		t.Error(one.String())
	}
	if err := Format(&two, load(t, one.String()), "note\nmore"); err != nil || one.String() != two.String() {
		t.Errorf("%v\n%s\n%s", err, one.String(), two.String())
	}
}

func TestUnits(t *testing.T) {
	for n, want := range map[int64]string{999: "999 B", 1000: "1 KB", 1550: "1.5 KB", 99_999: "99.9 KB", 250_400: "250 KB", 2_000_000: "2 MB", 2_290_000: "2.2 MB"} {
		if got := Size(n); got != want {
			t.Errorf("%d: have %s, want %s", n, got, want)
		}
	}
	for d, want := range map[time.Duration]string{600 * time.Millisecond: "600ms", 48 * time.Hour: "2d", 2 * time.Hour: "2h", 90 * time.Second: "1m30s", 20 * time.Minute: "20m"} {
		if got := Duration(d); got != want {
			t.Errorf("%v: have %s, want %s", d, got, want)
		}
	}
}
