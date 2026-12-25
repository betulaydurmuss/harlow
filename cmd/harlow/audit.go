package main

import (
	"fmt"
	"io"

	"github.com/betulaydurmuss/harlow/internal/report"
	"github.com/betulaydurmuss/harlow/internal/store"
	"github.com/betulaydurmuss/harlow/internal/waterfall"
)

func init() {
	register(command{"audit", "find what makes pages slow, against a budget if given", auditCmd})
	register(command{"pages", "list the page loads in a recording", pagesCmd})
	register(command{"requests", "list requests as a waterfall", requestsCmd})
	register(command{"request", "show one request with its phases and what caused it", requestCmd})
	register(command{"hosts", "list servers with their connections and waiting times", hostsCmd})
	register(command{"cache", "list static files with how long browsers may keep them", cacheCmd})
	register(command{"checks", "list the findings harlow can raise", checksCmd})
}

const input = "file.har (- for stdin)"

func auditCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("audit", stderr, input)
	bud, format := budgetFlag(fs), formatFlag(fs)
	level := fs.String("level", "", "list only findings at this level or worse: info, warn or bad")
	code := fs.String("code", "", "list only this finding, as harlow checks names it")
	limit := fs.Int("limit", 0, "list at most this many findings (0 for all)")
	failOn := fs.String("fail-on", "", "exit 1 when there is a finding at this level or worse: warn or bad")
	if err := parse(fs, args, 1); err != nil {
		return err
	}
	o := report.Options{Format: *format, Level: *level, Code: *code, Limit: *limit}
	if err := o.Check(); err != nil {
		return err
	}
	if *failOn != "" && *failOn != waterfall.Warn && *failOn != waterfall.Bad {
		return fmt.Errorf("fail-on %q: want warn or bad", *failOn)
	}
	r, b, err := open(fs, *bud)
	if err != nil {
		return err
	}
	name := ""
	if b != nil {
		name = b.Source
	}
	if err := report.Audit(stdout, r, name, o); err != nil {
		return err
	}
	if *failOn != "" && len(report.Pick(r.Findings, report.Options{Level: *failOn})) > 0 {
		return errFailed
	}
	return nil
}

// listCmd is a command that lists one part of a recording.
func listCmd(name string, write func(io.Writer, *store.Recording, string) error) func([]string, io.Writer, io.Writer) error {
	return func(args []string, stdout, stderr io.Writer) error {
		fs := newFlags(name, stderr, input)
		bud, format := budgetFlag(fs), formatFlag(fs)
		if err := parse(fs, args, 1); err != nil {
			return err
		}
		r, _, err := open(fs, *bud)
		if err != nil {
			return err
		}
		return write(stdout, r, *format)
	}
}

var (
	pagesCmd = listCmd("pages", func(w io.Writer, r *store.Recording, f string) error { return report.Pages(w, r.Pages, f) })
	hostsCmd = listCmd("hosts", func(w io.Writer, r *store.Recording, f string) error { return report.Hosts(w, r.Hosts, f) })
	cacheCmd = listCmd("cache", report.Cache)
)

// noPage says which pages there are.
func noPage(r *store.Recording, id string) error {
	return fmt.Errorf("no page %q in %s; harlow pages lists the %d there are", id, r.Info.Name, len(r.Pages))
}

func requestsCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("requests", stderr, input)
	bud, format := budgetFlag(fs), formatFlag(fs)
	page := fs.String("page", "", "list only this page, as harlow pages lists it, such as p2")
	if err := parse(fs, args, 1); err != nil {
		return err
	}
	r, _, err := open(fs, *bud)
	if err != nil {
		return err
	}
	if _, ok := r.PageFor(*page); *page != "" && !ok {
		return noPage(r, *page)
	}
	return report.Requests(stdout, r, *page, *format)
}

func requestCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("request", stderr, input)
	bud, format := budgetFlag(fs), formatFlag(fs)
	id := fs.String("id", "r1", "request, as harlow requests lists it")
	if err := parse(fs, args, 1); err != nil {
		return err
	}
	r, _, err := open(fs, *bud)
	if err != nil {
		return err
	}
	d, ok := r.Request(*id)
	if !ok {
		return fmt.Errorf("no request %q in %s; harlow requests lists them", *id, r.Info.Name)
	}
	return report.Request(stdout, d, *format)
}

func checksCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("checks", stderr, "")
	format := formatFlag(fs)
	if err := parse(fs, args, 0); err != nil {
		return err
	}
	return report.Checks(stdout, *format)
}
