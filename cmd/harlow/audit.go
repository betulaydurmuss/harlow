package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/demo"
	"github.com/betulaydurmuss/harlow/internal/har"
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
	register(command{"compare", "set two recordings of a page side by side", compareCmd})
	register(command{"scrub", "copy a recording without cookies, tokens and bodies", scrubCmd})
	register(command{"budget", "check a budget file, draft one or print an example", budgetCmd})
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

func compareCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("compare", stderr, "before.har after.har")
	format := formatFlag(fs)
	page := fs.String("page", "", "page of the first file (its first one by default)")
	with := fs.String("with", "", "page of the second file (the one with the same address by default)")
	if err := parse(fs, args, 2); err != nil {
		return err
	}
	set := store.NewSet(nil)
	before, err := readFile(set, fs.Arg(0), os.Stdin)
	if err != nil {
		return err
	}
	after, err := readFile(set, fs.Arg(1), nil)
	if err != nil {
		return err
	}
	p, ok := before.PageFor(*page)
	if !ok {
		return noPage(before, *page)
	}
	if *with == "" {
		*with = after.Match(p)
	}
	c, ok := waterfall.Compare(before.Result, p.ID, after.Result, *with)
	if !ok {
		return noPage(after, *with)
	}
	return report.Compare(stdout, c, *format)
}

func scrubCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("scrub", stderr, input)
	out := fs.String("o", "", "file to write; it must not exist yet (stdout by default)")
	if err := parse(fs, args, 1); err != nil {
		return err
	}
	in := io.Reader(os.Stdin)
	if fs.Arg(0) != "-" {
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	}
	w, done := stdout, func() error { return nil }
	if *out != "" {
		f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		w, done = f, f.Close
	}
	n, err := har.Scrub(in, w)
	if cerr := done(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stderr, "harlow: took out %d cookies, %d credential headers, %d secrets in URLs and forms, %d bodies\n", n.Cookies, n.Headers, n.Params, n.Bodies)
	return err
}

func budgetCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("budget", stderr, "[file.budget]")
	example := fs.Bool("example", false, "print an example")
	from := fs.String("from", "", "draft a budget that this recording just meets")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	switch {
	case *example && *from == "" && fs.NArg() == 0:
		_, err := io.WriteString(stdout, demo.Budget)
		return err
	case !*example && *from != "" && fs.NArg() == 0:
		r, err := readFile(store.NewSet(nil), *from, os.Stdin)
		if err != nil {
			return err
		}
		_, err = io.WriteString(stdout, r.Draft(r.Info.Name))
		return err
	case !*example && *from == "" && fs.NArg() == 1:
		b, err := loadBudget(fs.Arg(0))
		if err != nil {
			return err
		}
		var text strings.Builder
		if err := budget.Format(&text, b, ""); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%s is a valid budget:\n\n%s", b.Source, text.String())
		return err
	}
	fs.Usage()
	return errUsage
}

func checksCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("checks", stderr, "")
	format := formatFlag(fs)
	if err := parse(fs, args, 0); err != nil {
		return err
	}
	return report.Checks(stdout, *format)
}
