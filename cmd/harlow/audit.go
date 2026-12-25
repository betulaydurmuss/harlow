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

// noPage says which pages there are.
func noPage(r *store.Recording, id string) error {
	return fmt.Errorf("no page %q in %s; harlow pages lists the %d there are", id, r.Info.Name, len(r.Pages))
}
