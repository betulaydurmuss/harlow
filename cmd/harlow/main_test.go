package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// demoDir writes the demo files and returns a function that names them.
func demoDir(t *testing.T) func(string) string {
	t.Helper()
	dir := t.TempDir()
	if code, _, stderr := call("demo", "-dir", dir); code != 0 {
		t.Fatal(stderr)
	}
	return func(name string) string { return filepath.Join(dir, name) }
}

func call(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e)
	return code, o.String(), e.String()
}

func TestCommands(t *testing.T) {
	f := demoDir(t)
	before, after := f("shop-before.har"), f("shop-after.har")
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"version", 0, "harlow dev"},
		{"audit BEFORE", 0, "findings: "},
		{"audit -budget BUDGET BEFORE", 0, "budget shop.budget"},
		{"audit -fail-on bad BEFORE", 1, "server-error"},
		{"audit -fail-on bad AFTER", 0, "could be faster"},
		{"audit -fail-on warn AFTER", 1, "slow-server"},
		{"pages BEFORE", 0, "Trail boot"},
		{"requests -page p1 BEFORE", 0, "hero-winter.jpg"},
		{"request -id r3 BEFORE", 0, "https://www.shop.example/"},
		{"hosts BEFORE", 0, "fonts.typehouse.example"},
		{"cache -format json BEFORE", 0, `"lifetime"`},
		{"compare BEFORE AFTER", 0, "first byte"},
		{"compare -page p2 -with p3 BEFORE AFTER", 0, "Boots > Trail boot"},
		{"scrub AFTER", 0, `"log"`},
		{"budget -example", 0, "first-party"},
		{"budget -from AFTER", 0, "# Drafted from shop-after.har"},
		{"budget BUDGET", 0, "shop.budget is a valid budget"},
		{"checks", 0, "render-blocking"},
	} {
		args := strings.Fields(strings.NewReplacer("BEFORE", before, "AFTER", after, "BUDGET", f("shop.budget")).Replace(c.args))
		if code, out, stderr := call(args...); code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, no %q in %.300s%s", c.args, code, c.want, out, stderr)
		}
	}
}

func TestScrubToFile(t *testing.T) {
	f := demoDir(t)
	out := f("clean.har")
	code, _, stderr := call("scrub", "-o", out, f("shop-before.har"))
	if code != 0 || !strings.Contains(stderr, "took out 22 cookies, 3 credential headers") {
		t.Fatal(code, stderr)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "demo-key") || strings.Contains(string(b), "Bearer") {
		t.Error("left a secret")
	}
	if code, out, _ := call("audit", out); code != 0 || !strings.Contains(out, "3 pages, 93 requests") {
		t.Error("the scrubbed copy reads differently")
	}
}
