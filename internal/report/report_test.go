package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/betulaydurmuss/harlow/internal/demo"
	"github.com/betulaydurmuss/harlow/internal/store"
	"github.com/betulaydurmuss/harlow/internal/waterfall"
)

func recording(t *testing.T, after bool) *store.Recording {
	t.Helper()
	write := demo.WriteBefore
	if after {
		write = demo.WriteAfter
	}
	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		t.Fatal(err)
	}
	r, err := store.Read(&buf, "shop.har", "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func has(t *testing.T, s string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Errorf("no %q in\n%s", w, s)
		}
	}
}

func TestAudit(t *testing.T) {
	r := recording(t, false)
	var b strings.Builder
	if err := Audit(&b, r, "", Options{Format: Table}); err != nil {
		t.Fatal(err)
	}
	has(t, b.String(), "3 pages, 93 requests, no budget: something is broken", "server-error", "LEVEL")
	b.Reset()
	if err := Audit(&b, r, "x.budget", Options{Format: Markdown, Code: "redirects"}); err != nil {
		t.Fatal(err)
	}
	has(t, b.String(), "# Page load audit: shop.har", "## Pages", "### warn: Time lost to redirects", "*What to do:*", "budget x.budget")
	b.Reset()
	if err := Audit(&b, r, "", Options{Format: JSON, Level: "bad", Limit: 2}); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Findings []waterfall.Finding
	}
	if err := json.Unmarshal([]byte(b.String()), &v); err != nil || len(v.Findings) != 2 {
		t.Errorf("%v, %d findings", err, len(v.Findings))
	}
}

func TestNoFindings(t *testing.T) {
	r, err := store.Read(strings.NewReader(`{"log":{}}`), "empty.har", "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := Audit(&b, r, "", Options{Format: Table}); err != nil {
		t.Fatal(err)
	}
	has(t, b.String(), "0 pages, 0 requests, no budget: clean", "No findings.")
	b.Reset()
	if err := Audit(&b, r, "", Options{Format: Markdown}); err != nil {
		t.Fatal(err)
	}
	has(t, b.String(), "None.")
}

func TestOptions(t *testing.T) {
	for _, o := range []Options{{Format: "xml"}, {Format: Table, Level: "awful"}, {Format: Table, Code: "nope"}, {Format: Table, Limit: -1}} {
		if o.Check() == nil {
			t.Errorf("%+v passed", o)
		}
	}
}

func TestLists(t *testing.T) {
	r := recording(t, false)
	for name, x := range map[string]struct {
		write func(*strings.Builder, string) error
		want  []string
	}{
		"pages":    {func(b *strings.Builder, f string) error { return Pages(b, r.Pages, f) }, []string{"Trail boot"}},
		"requests": {func(b *strings.Builder, f string) error { return Requests(b, r, "p2", f) }, []string{"boot-18.jpg", "cached"}},
		"hosts":    {func(b *strings.Builder, f string) error { return Hosts(b, r.Hosts, f) }, []string{"tags.metrics.example", "outside"}},
		"cache":    {func(b *strings.Builder, f string) error { return Cache(b, r, f) }, []string{"checked only", "kept 1y"}},
		"checks":   {func(b *strings.Builder, f string) error { return Checks(b, f) }, []string{"queued", "budget"}},
	} {
		var b strings.Builder
		if err := x.write(&b, Table); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		has(t, b.String(), x.want...)
		b.Reset()
		if err := x.write(&b, JSON); err != nil || !json.Valid([]byte(b.String())) {
			t.Errorf("%s: bad JSON, %v", name, err)
		}
		if x.write(&b, "xml") == nil {
			t.Errorf("%s: took xml", name)
		}
	}
}

func TestRequest(t *testing.T) {
	r := recording(t, false)
	d, _ := r.Request("r25")
	for _, f := range []string{Table, Markdown} {
		var b strings.Builder
		if err := Request(&b, d, f); err != nil {
			t.Fatal(err)
		}
		has(t, b.String(), "icons.css", "theme.css", "deep-chain", "lookup")
	}
}

func TestCompare(t *testing.T) {
	a, z := recording(t, false), recording(t, true)
	c, ok := waterfall.Compare(a.Result, "", z.Result, "")
	if !ok {
		t.Fatal("no comparison")
	}
	var b strings.Builder
	if err := Compare(&b, c, Table); err != nil {
		t.Fatal(err)
	}
	has(t, b.String(), "MEASURE", "-7", "removed", "added", "about the same.")
}

func TestBar(t *testing.T) {
	q := waterfall.Request{Start: 50, Time: 50, Phases: waterfall.Phases{Queue: 25}}
	want := strings.Repeat(" ", 16) + strings.Repeat(".", 8) + strings.Repeat("#", 8)
	if got := bar(q, 100); got != want {
		t.Errorf("%q", got)
	}
	for _, q := range []waterfall.Request{{}, {Start: 100}, {Start: 99.9, Time: 0.1}} {
		if got := bar(q, 100); len(got) != barWidth || !strings.Contains(got, "#") {
			t.Errorf("%q", got)
		}
	}
}

func TestMarkdownIsEscaped(t *testing.T) {
	if got := md("<b>|*x*\n"); got != `&lt;b&gt;\|\*x\* ` {
		t.Errorf("%q", got)
	}
}
