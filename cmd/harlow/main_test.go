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

func TestWrongUse(t *testing.T) {
	f := demoDir(t)
	before := f("shop-before.har")
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"", 2, "usage: harlow <command>"},
		{"help", 2, "commands:"},
		{"nope", 2, `unknown command "nope"`},
		{"audit", 2, "usage: harlow audit"},
		{"audit -nope x", 2, "flag provided but not defined"},
		{"audit -h", 2, "-fail-on"},
		{"audit missing.har", 1, "missing.har"},
		{"audit " + f("shop.budget"), 1, "not a HAR file"},
		{"audit -budget " + before + " " + before, 1, "shop-before.har:1:"},
		{"audit -fail-on info " + before, 1, "want warn or bad"},
		{"audit -code nope " + before, 1, "no finding is called"},
		{"pages -format xml " + before, 1, "not table"},
		{"requests -page p9 " + before, 1, `no page "p9"`},
		{"request -id r999 " + before, 1, `no request "r999"`},
		{"compare " + before, 2, "before.har after.har"},
		{"compare -page p9 " + before + " " + before, 1, `no page "p9"`},
		{"compare -with p9 " + before + " " + before, 1, `no page "p9"`},
		{"budget", 2, "usage: harlow budget"},
		{"budget -example -from x", 2, "usage"},
		{"scrub -o " + before + " " + before, 1, "exist"},
		{"serve -addr 0.0.0.0:0", 1, "refusing to listen"},
		{"serve -addr 0.0.0.0:0 -listen-any -token=", 1, "needs -token"},
		{"serve -budget x -no-budget", 1, "contradict"},
		{"serve -addr 127.0.0.1:0 " + f("*.nothing"), 1, "no files match"},
	} {
		if code, _, stderr := call(strings.Fields(c.args)...); code != c.code || !strings.Contains(stderr, c.want) {
			t.Errorf("%s: exit %d, no %q in %.300s", c.args, code, c.want, stderr)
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

func TestListen(t *testing.T) {
	for addr, ok := range map[string]bool{"127.0.0.1:1": true, "[::1]:1": true, "localhost:1": true, "0.0.0.0:1": false, "192.0.2.1:1": false, "nothing": false} {
		if err := checkListen(addr, false); (err == nil) != ok {
			t.Errorf("%s: %v", addr, err)
		}
	}
	if checkListen("0.0.0.0:1", true) != nil {
		t.Error("-listen-any permits it")
	}
	if u := panelURL("127.0.0.1:1", "a b"); u != "http://127.0.0.1:1/?token=a+b" {
		t.Error(u)
	}
}
