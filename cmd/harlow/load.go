package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/store"
)

// loadBudget reads the budget file named, or returns nil for none.
func loadBudget(name string) (*budget.Budget, error) {
	if name == "" {
		return nil, nil
	}
	f, err := os.Open(name) //nolint:gosec // reading the file the user named is the point
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return budget.Load(f, filepath.Base(name))
}

// expand resolves glob patterns itself, for shells and containers that do
// not; a pattern that matches nothing is an error.
func expand(args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		if !strings.ContainsAny(a, "*?[") {
			out = append(out, a)
			continue
		}
		m, err := filepath.Glob(a)
		if err != nil {
			return nil, err
		}
		if len(m) == 0 {
			return nil, fmt.Errorf("%s: no files match", a)
		}
		out = append(out, m...)
	}
	return out, nil
}

// readFile adds one recording to set, "-" meaning stdin.
func readFile(set *store.Set, name string, stdin io.Reader) (*store.Recording, error) {
	if name == "-" {
		if stdin == nil {
			return nil, errors.New("standard input cannot be read here")
		}
		return set.Add(stdin, "stdin", "stdin")
	}
	f, err := os.Open(name) //nolint:gosec // reading the file the user named is the point
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := set.Add(f, filepath.Base(name), name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return r, nil
}

func budgetFlag(fs *flag.FlagSet) *string {
	return fs.String("budget", "", "budget file with the site's hosts and limits")
}

func formatFlag(fs *flag.FlagSet) *string {
	return fs.String("format", "table", "output: table, json or markdown")
}

// parse reads flags and checks that n files follow.
func parse(fs *flag.FlagSet, args []string, n int) error {
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != n {
		fs.Usage()
		return errUsage
	}
	return nil
}

// open reads the budget and the recording named on the command line.
func open(fs *flag.FlagSet, budgetFile string) (*store.Recording, *budget.Budget, error) {
	b, err := loadBudget(budgetFile)
	if err != nil {
		return nil, nil, err
	}
	r, err := readFile(store.NewSet(b), fs.Arg(0), os.Stdin)
	return r, b, err
}
