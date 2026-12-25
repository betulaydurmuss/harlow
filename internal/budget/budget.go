// Package budget reads what a site expects of its pages: its own hosts,
// the outside ones it knows about, how long pages and servers may take
// and how much a page may weigh.
package budget

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Defaults for the thresholds a budget does not set.
const (
	DefaultMaxWait     = 600 * time.Millisecond
	DefaultMaxQueue    = 300 * time.Millisecond
	DefaultMaxBlocking = time.Second
	DefaultMaxDepth    = 4
	DefaultHeavyImage  = 300_000
	DefaultMinCache    = 7 * 24 * time.Hour
)

// Thresholds are what single requests are compared against.
type Thresholds struct {
	// MaxWait is the longest a server may take to answer.
	MaxWait time.Duration
	// MaxQueue is the longest a request may wait for a connection.
	MaxQueue time.Duration
	// MaxBlocking is the longest styles and scripts may hold the page.
	MaxBlocking time.Duration
	// MaxDepth is the longest chain of files that load one another.
	MaxDepth   int
	HeavyImage int64
	// MinCache is the shortest lifetime static files should have.
	MinCache time.Duration
}

// Budget is a parsed budget file. Zero values are not set.
type Budget struct {
	Source     string   `json:"source"`
	FirstParty []string `json:"first_party"`
	ThirdParty []string `json:"third_party"`

	MaxLoad      time.Duration `json:"-"`
	MaxFirstByte time.Duration `json:"-"`
	MaxRequests  int           `json:"-"`
	MaxWeight    int64         `json:"-"`
	MaxScript    int64         `json:"-"`
	MaxImage     int64         `json:"-"`
	MaxHosts     int           `json:"-"`

	Set Thresholds `json:"-"`
}

// Thresholds returns the thresholds with defaults filled in. A nil
// budget has only defaults.
func (b *Budget) Thresholds() Thresholds {
	t := Thresholds{DefaultMaxWait, DefaultMaxQueue, DefaultMaxBlocking, DefaultMaxDepth, DefaultHeavyImage, DefaultMinCache}
	if b == nil {
		return t
	}
	s := b.Set
	if s.MaxWait > 0 {
		t.MaxWait = s.MaxWait
	}
	if s.MaxQueue > 0 {
		t.MaxQueue = s.MaxQueue
	}
	if s.MaxBlocking > 0 {
		t.MaxBlocking = s.MaxBlocking
	}
	if s.MaxDepth > 0 {
		t.MaxDepth = s.MaxDepth
	}
	if s.HeavyImage > 0 {
		t.HeavyImage = s.HeavyImage
	}
	if s.MinCache > 0 {
		t.MinCache = s.MinCache
	}
	return t
}

// Match reports whether a host matches a pattern: equal ignoring case, or
// below the domain after a leading "*.".
func Match(pattern, host string) bool {
	if pattern == "" || host == "" {
		return false
	}
	pattern, host = strings.ToLower(pattern), strings.ToLower(host)
	if d, ok := strings.CutPrefix(pattern, "*"); ok {
		return strings.HasPrefix(d, ".") && len(host) > len(d) && strings.HasSuffix(host, d)
	}
	return pattern == host
}

func matchAny(patterns []string, host string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return Match(p, host) })
}

// NamesFirst reports whether the budget says which hosts are the site's.
func (b *Budget) NamesFirst() bool { return b != nil && len(b.FirstParty) > 0 }

// NamesThird reports whether the budget lists the outside hosts allowed.
func (b *Budget) NamesThird() bool { return b != nil && len(b.ThirdParty) > 0 }

// First reports whether host is one of the site's own.
func (b *Budget) First(host string) bool { return b != nil && matchAny(b.FirstParty, host) }

// Allowed reports whether host is an outside host the site knows about.
func (b *Budget) Allowed(host string) bool { return b != nil && matchAny(b.ThirdParty, host) }

// maxLine and maxEntries bound a budget file.
const (
	maxLine    = 4096
	maxEntries = 10000
)

// Load reads a budget. Errors name source and the line.
func Load(r io.Reader, source string) (*Budget, error) {
	b := &Budget{Source: source, FirstParty: []string{}, ThirdParty: []string{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, maxLine), maxLine)
	n, entries := 0, 0
	seen := map[string]bool{}
	for sc.Scan() {
		n++
		text, _, _ := strings.Cut(sc.Text(), "#")
		f := strings.Fields(text)
		if len(f) == 0 {
			continue
		}
		if entries += len(f); entries > maxEntries {
			return nil, fmt.Errorf("%s:%d: more than %d entries", source, n, maxEntries)
		}
		if err := b.statement(f[0], f[1:], seen); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", source, n, err)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s:%d: %w", source, n+1, err)
	}
	return b, nil
}

func (b *Budget) statement(key string, args []string, seen map[string]bool) error {
	if len(args) == 0 {
		return fmt.Errorf("%s needs a value", key)
	}
	switch key {
	case "first-party":
		return addHosts(&b.FirstParty, args)
	case "third-party":
		return addHosts(&b.ThirdParty, args)
	}
	if len(args) != 1 {
		return fmt.Errorf("%s takes one value", key)
	}
	if seen[key] {
		return fmt.Errorf("%s is set twice", key)
	}
	seen[key] = true
	for _, f := range b.fields() {
		if f.key != key {
			continue
		}
		var err error
		switch p := f.at.(type) {
		case *time.Duration:
			*p, err = duration(args[0])
		case *int64:
			*p, err = size(args[0])
		case *int:
			if *p, err = strconv.Atoi(args[0]); err != nil || *p < 1 {
				err = fmt.Errorf("%q is not a number above 0", args[0])
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		return nil
	}
	return fmt.Errorf("unknown statement %q", key)
}

// field is a statement that takes one value.
type field struct {
	key string
	at  any
}

func (b *Budget) fields() []field {
	return []field{
		{"max-load", &b.MaxLoad}, {"max-first-byte", &b.MaxFirstByte}, {"max-requests", &b.MaxRequests}, {"max-weight", &b.MaxWeight},
		{"max-script", &b.MaxScript}, {"max-image", &b.MaxImage}, {"max-hosts", &b.MaxHosts},
		{"max-wait", &b.Set.MaxWait}, {"max-queue", &b.Set.MaxQueue}, {"max-blocking", &b.Set.MaxBlocking}, {"max-depth", &b.Set.MaxDepth},
		{"heavy-image", &b.Set.HeavyImage}, {"min-cache", &b.Set.MinCache},
	}
}

func addHosts(list *[]string, args []string) error {
	for _, a := range args {
		a = strings.ToLower(strings.TrimSuffix(a, "."))
		name := strings.TrimPrefix(a, "*.")
		if name == "" || strings.ContainsAny(name, "*@/") {
			return fmt.Errorf("%q is not a host name", a)
		}
		if !slices.Contains(*list, a) {
			*list = append(*list, a)
		}
	}
	return nil
}

func duration(s string) (time.Duration, error) {
	var d time.Duration
	var err error
	if n, ok := strings.CutSuffix(s, "d"); ok {
		var days int
		days, err = strconv.Atoi(n)
		if days > 3650 {
			return 0, errors.New("more than ten years")
		}
		d = time.Duration(days) * 24 * time.Hour
	} else {
		d, err = time.ParseDuration(s)
	}
	if err != nil {
		return 0, fmt.Errorf("%q is not a duration such as 600ms, 4s or 7d", s)
	}
	if d <= 0 {
		return 0, errors.New("a duration must be above 0")
	}
	return d, nil
}

var units = []struct {
	name string
	n    float64
}{{"MB", 1e6}, {"KB", 1e3}, {"B", 1}}

func size(s string) (int64, error) {
	for _, u := range units {
		n, ok := strings.CutSuffix(strings.ToUpper(s), u.name)
		if !ok {
			continue
		}
		f, err := strconv.ParseFloat(n, 64)
		if err != nil || !(f*u.n >= 1 && f*u.n <= 1e12) {
			break
		}
		return int64(f * u.n), nil
	}
	return 0, fmt.Errorf("%q is not a size such as 300KB or 2MB", s)
}

// Size writes n bytes with the unit budgets use.
func Size(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 100_000:
		return strconv.FormatFloat(float64(n/100)/10, 'f', -1, 64) + " KB"
	case n < 1_000_000:
		return fmt.Sprintf("%d KB", n/1000)
	}
	return strconv.FormatFloat(float64(n/100_000)/10, 'f', -1, 64) + " MB"
}

// Duration writes d the way a budget does.
func Duration(d time.Duration) string {
	if d >= 24*time.Hour && d%(24*time.Hour) == 0 {
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	}
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// Format writes the budget as a file Load reads back, with note as a
// comment on top.
func Format(w io.Writer, b *Budget, note string) error {
	var out strings.Builder
	for l := range strings.Lines(note) {
		out.WriteString("# " + strings.TrimRight(l, "\n") + "\n")
	}
	list := func(key string, vals []string) {
		for part := range slices.Chunk(vals, 5) {
			out.WriteString(key + " " + strings.Join(part, " ") + "\n")
		}
	}
	list("first-party", b.FirstParty)
	list("third-party", b.ThirdParty)
	for _, f := range b.fields() {
		v := ""
		switch p := f.at.(type) {
		case *time.Duration:
			if *p > 0 {
				v = Duration(*p)
			}
		case *int64:
			if *p > 0 {
				v = exact(*p)
			}
		case *int:
			if *p > 0 {
				v = strconv.Itoa(*p)
			}
		}
		if v != "" {
			out.WriteString(f.key + " " + v + "\n")
		}
	}
	_, err := io.WriteString(w, out.String())
	return err
}

// exact writes a size without losing a byte.
func exact(n int64) string {
	switch {
	case n%100_000 == 0 && n >= 1_000_000:
		return strconv.FormatFloat(float64(n)/1e6, 'f', -1, 64) + "MB"
	case n%1000 == 0:
		return strconv.FormatInt(n/1000, 10) + "KB"
	}
	return strconv.FormatInt(n, 10) + "B"
}
