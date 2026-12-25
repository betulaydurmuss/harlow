package waterfall

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/har"
)

// call describes one request of a test page; start and phases are in
// milliseconds.
type call struct {
	url, by, kind, prio string
	at                  int
	phases              [6]float64 // blocked, connect, send, wait, receive, dns
	status              int
	size, weight        int
	keep, etag          string
	proto               string
	headers             []string
	sent                []string
	to                  string
	cached, page        string
	mime                string
}

const base = "2026-12-14T09:00:"

func at(ms int) string {
	sec := ms / 1000
	return base + string(rune('0'+sec/10)) + string(rune('0'+sec%10)) + "." + string(rune('0'+ms%1000/100)) + string(rune('0'+ms%100/10)) + string(rune('0'+ms%10)) + "Z"
}

func headers(lines []string) []map[string]string {
	out := []map[string]string{}
	for _, l := range lines {
		k, v, _ := strings.Cut(l, ": ")
		out = append(out, map[string]string{"name": k, "value": v})
	}
	return out
}

type m = map[string]any

// build turns calls into a recording by way of a HAR file. pages are ids
// with their start in milliseconds.
func build(t *testing.T, pages []m, calls ...call) *har.Archive {
	t.Helper()
	entries := []m{}
	for _, c := range calls {
		if c.status == 0 {
			c.status = 200
		}
		if c.status < 0 {
			c.status = 0
		}
		if c.proto == "" {
			c.proto = "h2"
		}
		got := c.headers
		if c.keep != "" {
			got = append(got, "Cache-Control: "+c.keep)
		}
		if c.etag != "" {
			got = append(got, "ETag: "+c.etag)
		}
		p := c.phases
		e := m{
			"pageref": c.page, "startedDateTime": at(c.at), "time": p[0] + p[1] + p[2] + p[3] + p[4] + p[5],
			"request":   m{"method": "GET", "url": c.url, "headers": headers(c.sent)},
			"response":  m{"status": c.status, "httpVersion": c.proto, "headers": headers(got), "content": m{"size": c.size, "mimeType": c.mime}, "redirectURL": c.to, "_transferSize": c.weight},
			"timings":   m{"blocked": p[0], "connect": p[1], "send": p[2], "wait": p[3], "receive": p[4], "dns": p[5]},
			"_priority": c.prio, "_resourceType": c.kind, "_initiator": m{"type": "parser", "url": c.by},
		}
		if c.cached != "" {
			e["_fromCache"] = c.cached
		}
		entries = append(entries, e)
	}
	b, err := json.Marshal(m{"log": m{"version": "1.2", "pages": pages, "entries": entries}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := har.Read(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const (
	home = "https://www.shop.example/"
	cdn  = "https://static.shop.example/"
	year = "max-age=31536000"
)

// quick are phases that raise nothing.
var quick = [6]float64{0, 0, 1, 40, 9, 0}

func doc() call {
	return call{url: home, kind: "document", prio: "VeryHigh", phases: quick, keep: "no-store", weight: 9000}
}

func analyze(t *testing.T, bud string, calls ...call) *Result {
	t.Helper()
	return Analyze(build(t, nil, calls...), rules(t, bud))
}

func rules(t *testing.T, s string) *budget.Budget {
	t.Helper()
	if s == "" {
		return nil
	}
	b, err := budget.Load(strings.NewReader(s), "test")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func codes(res *Result) string {
	var out []string
	for _, f := range res.Findings {
		out = append(out, f.Code)
	}
	return strings.Join(out, " ")
}

func TestPhasesAndPage(t *testing.T) {
	res := analyze(t, "",
		doc(),
		call{url: cdn + "a.css", by: home, kind: "stylesheet", prio: "VeryHigh", at: 60, phases: quick, keep: year, etag: "1", weight: 500},
		call{url: cdn + "f.woff2", by: cdn + "a.css", kind: "font", prio: "High", at: 115, phases: quick, keep: year, etag: "1", weight: 700},
		call{url: "https://tags.metrics.example/t.js", by: home, kind: "script", prio: "Low", at: 61, phases: [6]float64{0, 0, 1, 200, 9, 0}, weight: 300},
	)
	p := res.Pages[0]
	if p.FirstByte != 41 || p.Unblocked != 110 || p.Finish != 271 || p.Requests != 4 || p.Hosts != 3 || p.Third != 1 || p.Weight != 10500 {
		t.Errorf("%+v", p)
	}
	if strings.Join(p.Chain, " ") != "r1 r2" {
		t.Errorf("chain %v", p.Chain)
	}
	f := res.Requests[3]
	if f.Name != "f.woff2" || f.Depth != 3 || f.Parent != "r2" || f.Blocking || f.Third {
		t.Errorf("%+v", f)
	}
	if s := res.Requests[2]; s.Blocking || !s.Third {
		t.Errorf("a deferred outside script: %+v", s)
	}
	if codes(res) != "" {
		t.Errorf("found %s", codes(res))
	}
	if p.Again != 2 || p.AgainWeight != 9300 {
		t.Errorf("a day later: %d, %d", p.Again, p.AgainWeight)
	}
}

func TestSplitWithoutPages(t *testing.T) {
	pages := []m{{"id": "a", "startedDateTime": at(0)}, {"id": "b", "startedDateTime": at(5000)}, {"id": "empty", "startedDateTime": at(9000)}}
	a := build(t, pages, doc(), call{url: home + "x", at: 300, page: "gone", phases: quick}, call{url: home + "y", at: 5200, phases: quick}, call{url: home + "z", at: 5100, page: "a", phases: quick})
	res := Analyze(a, nil)
	if len(res.Pages) != 2 || res.Pages[0].Requests != 3 || res.Pages[1].Requests != 1 {
		t.Errorf("%+v", res.Pages)
	}
}

func TestEmpty(t *testing.T) {
	res := analyze(t, "max-load 1s")
	if len(res.Pages) != 0 || len(res.Findings) != 0 || res.Draft("x") == "" {
		t.Errorf("%+v", res)
	}
	if _, ok := Compare(res, "", res, ""); ok {
		t.Error("nothing to compare")
	}
}

func TestFindings(t *testing.T) {
	css := call{url: cdn + "a.css", by: home, kind: "stylesheet", mime: "text/css", at: 60, phases: quick, keep: year, etag: "1", size: 900, weight: 900}
	jpg := css
	jpg.url, jpg.kind, jpg.mime = cdn+"a.jpg", "image", "image/jpeg"
	mk := func(c call, f func(*call)) call { f(&c); return c }
	many := func(n int, c call) []call {
		out := []call{doc()}
		for i := range n {
			c.url = cdn + string(rune('a'+i)) + ".jpg"
			out = append(out, c)
		}
		return out
	}
	for _, x := range []struct {
		code   string
		bud    string
		calls  []call
		detail string
	}{
		{"server-error", "", []call{doc(), mk(css, func(c *call) { c.status = 503 })}, "answered 503"},
		{"failed-request", "", []call{doc(), mk(css, func(c *call) { c.status = 404 })}, "answered 404"},
		{"failed-request", "", []call{doc(), mk(css, func(c *call) { c.status = -1 })}, "blocked, cancelled or cut off"},
		{"mixed-content", "", []call{doc(), mk(jpg, func(c *call) { c.url = "http://static.shop.example/a.jpg" })}, "image asked for"},
		{"secret-in-url", "", []call{doc(), mk(jpg, func(c *call) { c.url += "?api_key=x" })}, "sends api_key"},
		{"shared-private", "", []call{mk(doc(), func(c *call) { c.keep, c.headers = "public, max-age=60", []string{"Set-Cookie: a=b"} })}, "sets a cookie, and shared caches may keep it 1m"},
		{"shared-private", "", []call{doc(), mk(jpg, func(c *call) { c.keep, c.sent = "public, "+year, []string{"Authorization: Basic x"} })}, "signed-in user"},
		{"over-budget", "max-requests 1", []call{doc(), css}, "2, the budget is 1"},
		{"over-budget", "max-weight 1KB", []call{doc()}, "9 KB, the budget is 1 KB"},
		{"over-budget", "max-first-byte 10ms", []call{doc()}, "41ms, the budget is 10ms"},
		{"slow-server", "max-wait 30ms", []call{doc()}, "40ms before the first byte, more than 30ms"},
		{"queued", "", []call{doc(), mk(css, func(c *call) { c.phases[0] = 400 })}, "1 request waited more than 300ms to be sent, the longest 400ms, over h2"},
		{"render-blocking", "", []call{doc(), mk(css, func(c *call) { c.phases[4] = 1500 })}, "1 file held the page for 1.6s"},
		{"deep-chain", "max-depth 2", []call{doc(), css, mk(jpg, func(c *call) { c.by, c.at = cdn+"a.css", 200 })}, "3 files in a row: / > a.css > a.jpg"},
		{"redirects", "", []call{mk(doc(), func(c *call) { c.url, c.status, c.to = "https://shop.example/", 301, home }), mk(doc(), func(c *call) { c.at = 60 })}, "1 redirect before the file, 50ms"},
		{"no-lifetime", "", []call{doc(), mk(css, func(c *call) { c.keep = "" })}, "1 file, 900 B, without Cache-Control"},
		{"short-lifetime", "", []call{doc(), mk(css, func(c *call) { c.keep = "max-age=60" })}, "kept 1m; want at least 7d"},
		{"no-validator", "", []call{doc(), mk(css, func(c *call) { c.etag = "" })}, "1 file with neither"},
		{"duplicate-request", "", []call{doc(), css, mk(css, func(c *call) { c.at = 160 })}, "fetched again 100ms after"},
		{"uncompressed", "", []call{doc(), mk(css, func(c *call) { c.size, c.weight = 50_000, 50_000 })}, "1 file, 50 KB, without Content-Encoding"},
		{"heavy-image", "heavy-image 10KB", []call{doc(), mk(jpg, func(c *call) { c.weight = 20_000 })}, "20 KB of image/jpeg, more than 10 KB"},
		{"unlisted-host", "third-party a.example", []call{doc(), mk(css, func(c *call) { c.url = "https://b.example/x.css" })}, "first asked for by www.shop.example/"},
		{"reconnects", "", many(3, mk(jpg, func(c *call) { c.phases[1] = 30 })), "3 connections on one page where 2 would do"},
		{"old-protocol", "", many(6, mk(jpg, func(c *call) { c.proto = "http/1.1" })), "6 requests over http/1.1"},
		{"cookie-weight", "", []call{doc(), mk(jpg, func(c *call) { c.sent = []string{"Cookie: " + strings.Repeat("x", 1200)} })}, "1.2 KB of cookies with 1 static file"},
		{"no-timing", "", []call{mk(doc(), func(c *call) { c.phases = [6]float64{} })}, "1 request without phases"},
	} {
		res := analyze(t, x.bud, x.calls...)
		if codes(res) != x.code {
			t.Errorf("%s: found %q", x.code, codes(res))
			continue
		}
		if f := res.Findings[0]; !strings.Contains(f.Detail, x.detail) || f.Level != CheckFor(x.code).Level {
			t.Errorf("%s: %s, want %s", x.code, f.Detail, x.detail)
		}
	}
}

func TestRefetched(t *testing.T) {
	pages := []m{{"id": "a", "startedDateTime": at(0)}, {"id": "b", "startedDateTime": at(5000)}}
	img := call{url: cdn + "a.jpg", by: home, kind: "image", page: "a", at: 60, phases: quick, keep: year, etag: "1", weight: 900}
	d := doc()
	d.page = "a"
	d2, img2 := d, img
	d2.page, d2.at, img2.page, img2.at = "b", 5000, "b", 5060
	res := Analyze(build(t, pages, d, img, d2, img2), nil)
	if codes(res) != "refetched" || !strings.Contains(res.Findings[0].Detail, "the copy from 5.0s before was good for 1y") {
		t.Errorf("%q %+v", codes(res), res.Findings)
	}
	img2.cached = "disk"
	if res := Analyze(build(t, pages, d, img, d2, img2), nil); codes(res) != "" || res.Summary.Cached != 1 {
		t.Errorf("a cached file is no second download: %q", codes(res))
	}
}

func TestFirstPartyFromBudget(t *testing.T) {
	c := call{url: "https://cdn.other.example/a.jpg", by: home, kind: "image", at: 60, phases: quick, weight: 9}
	if res := analyze(t, "first-party *.shop.example cdn.other.example", doc(), c); res.Requests[1].Third || codes(res) == "" {
		t.Error("the budget names the host as the site's own")
	}
	if res := analyze(t, "", doc(), c); !res.Requests[1].Third {
		t.Error("another domain is an outside one")
	}
}

func TestRequestDetail(t *testing.T) {
	res := analyze(t, "", doc(), call{url: cdn + "a.css", by: home, kind: "stylesheet", at: 60, phases: quick, weight: 900})
	d, ok := res.Request("r2")
	if !ok || len(d.Path) != 2 || d.Path[0].ID != "r1" || len(d.Findings) != 2 {
		t.Errorf("%v %+v", ok, d)
	}
	if _, ok := res.Request("r9"); ok {
		t.Error("found a request that is not there")
	}
}

func TestCompare(t *testing.T) {
	img := func(name string, w int) call {
		return call{url: cdn + name, by: home, kind: "image", at: 60, phases: quick, keep: year, etag: "1", weight: w}
	}
	a := analyze(t, "", doc(), img("app.1f2e3d4c.jpg", 1000), img("gone.jpg", 50), img("same.jpg", 70))
	b := analyze(t, "", doc(), img("app.99aa88bb.jpg", 3000), img("same.jpg", 71), img("new.jpg", 60))
	c, ok := Compare(a, "", b, b.Match(a.Pages[0]))
	if !ok {
		t.Fatal("no comparison")
	}
	var got []string
	for _, x := range c.Changes {
		got = append(got, x.What+" "+x.File)
	}
	want := "changed static.shop.example/app.*.jpg, added static.shop.example/new.jpg, removed static.shop.example/gone.jpg, same static.shop.example/same.jpg, same www.shop.example/"
	if strings.Join(got, ", ") != want {
		t.Errorf("have %s", strings.Join(got, ", "))
	}
	if _, ok := Compare(a, "p7", b, ""); ok {
		t.Error("there is no p7")
	}
}

func TestStableKeepsWords(t *testing.T) {
	for in, want := range map[string]string{"/js/app-0123456789abcdef.js": "/js/app-*.js", "/facade.js": "/facade.js", "/a.decade.js": "/a.decade.js", "/v/deadbeef01": "/v/deadbeef01"} {
		if got := stable(&request{path: in}); got != want {
			t.Errorf("%s: have %s, want %s", in, got, want)
		}
	}
}

func TestDraftIsMet(t *testing.T) {
	calls := []call{doc(), {url: "https://tags.metrics.example/t.js", by: home, kind: "script", at: 60, phases: quick, weight: 90_000}}
	text := analyze(t, "", calls...).Draft("x.har")
	if res := analyze(t, text, calls...); codes(res) != "" {
		t.Errorf("the recording breaks its own draft: %s\n%s", codes(res), text)
	}
	if !strings.Contains(text, "third-party tags.metrics.example\n") {
		t.Error(text)
	}
}

func TestChecksAreComplete(t *testing.T) {
	seen := map[string]bool{}
	last := 4
	for _, c := range Checks {
		if seen[c.Code] || c.Title == "" || c.Why == "" || c.Fix == "" || Rank(c.Level) == 0 || Rank(c.Level) > last {
			t.Errorf("%+v", c)
		}
		seen[c.Code], last = true, Rank(c.Level)
	}
	if CheckFor("x").Why != "" {
		t.Error("x is no check")
	}
}

func TestOrg(t *testing.T) {
	for in, want := range map[string]string{"www.shop.example": "shop.example", "a.b.shop.co.uk": "shop.co.uk", "localhost": "localhost", "192.0.2.1": "192.0.2.1", "x.com.tr": "x.com.tr"} {
		if got := org(in); got != want {
			t.Errorf("%s: have %s", in, got)
		}
	}
}

func TestMillis(t *testing.T) {
	for in, want := range map[float64]string{-1: "-", 0: "0ms", 999.4: "999ms", 999.6: "1.0s", 9949: "9.9s", 12_300: "12s", 600_000: "10m"} {
		if got := Millis(in); got != want {
			t.Errorf("%v: have %s, want %s", in, got, want)
		}
	}
}

func TestFiles(t *testing.T) {
	res := analyze(t, "", doc(),
		call{url: cdn + "kept.jpg", by: home, kind: "image", at: 60, phases: quick, keep: year, etag: "1", weight: 9000},
		call{url: cdn + "bare.jpg", by: home, kind: "image", at: 60, phases: quick, weight: 10},
		call{url: cdn + "asked.jpg", by: home, kind: "image", at: 60, phases: quick, etag: "1", weight: 5000})
	fs := res.Files()
	names := []string{}
	for _, f := range fs {
		names = append(names, f.Path)
	}
	if !slices.Equal(names, []string{"/bare.jpg", "/asked.jpg", "/kept.jpg"}) || !fs[1].Checked || fs[2].Again || fs[0].Level != Warn {
		t.Errorf("%+v", fs)
	}
}
