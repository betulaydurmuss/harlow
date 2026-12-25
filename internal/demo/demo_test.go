package demo

import (
	"bytes"
	"io"
	"net/netip"
	"strings"
	"testing"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/har"
	"github.com/betulaydurmuss/harlow/internal/waterfall"
)

func result(t *testing.T, write func(io.Writer) error) *waterfall.Result {
	t.Helper()
	b, err := budget.Load(strings.NewReader(Budget), "demo.budget")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		t.Fatal(err)
	}
	a, err := har.Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return waterfall.Analyze(a, b)
}

func TestSameEveryTime(t *testing.T) {
	var a, b bytes.Buffer
	if WriteBefore(&a) != nil || WriteBefore(&b) != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("the demo changes from run to run")
	}
}

func TestBeforeShowsNearlyEverything(t *testing.T) {
	found := map[string]bool{}
	for _, f := range result(t, WriteBefore).Findings {
		found[f.Code] = true
	}
	for _, c := range waterfall.Checks {
		if !found[c.Code] && c.Code != "no-validator" {
			t.Errorf("no %s", c.Code)
		}
	}
}

func TestAfterIsBetter(t *testing.T) {
	before, after := result(t, WriteBefore), result(t, WriteAfter)
	if after.Summary.Bad != 0 || after.Summary.Warn == 0 || after.Summary.Warn > 4 {
		t.Errorf("%+v", after.Findings)
	}
	for i, p := range after.Pages {
		if q := before.Pages[i]; p.Load >= q.Load || p.Weight >= q.Weight || p.URL != q.URL {
			t.Errorf("%s did not improve", p.Title)
		}
	}
}

func TestOnlyDocumentationAddresses(t *testing.T) {
	nets := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24")}
	for _, s := range []site{before(), after()} {
		for name, h := range s.hosts {
			ip := netip.MustParseAddr(h.ip)
			if !strings.HasSuffix(name, ".example") || !nets[0].Contains(ip) && !nets[1].Contains(ip) && !nets[2].Contains(ip) {
				t.Errorf("%s at %s", name, h.ip)
			}
		}
		for _, v := range s.visits {
			for _, f := range v.files {
				if _, ok := s.hosts[hostOf(f.url)]; !ok {
					t.Errorf("no host for %s", f.url)
				}
			}
		}
	}
}
