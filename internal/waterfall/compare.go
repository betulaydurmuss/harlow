package waterfall

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Measure is one number of a page, before and after.
type Measure struct {
	Name   string  `json:"name"`
	Unit   string  `json:"unit"` // ms, bytes or ""
	Before float64 `json:"before"`
	After  float64 `json:"after"`
}

// What happened to a file between two loads.
const (
	Added   = "added"
	Removed = "removed"
	Changed = "changed"
	Same    = "same"
)

// Change is one file before and after. A side without the file is -1.
type Change struct {
	What string `json:"what"`
	// File is the host and path, with hashes in the name replaced by *.
	File         string  `json:"file"`
	Kind         string  `json:"kind"`
	Third        bool    `json:"third"`
	BeforeWeight int64   `json:"before_weight"`
	AfterWeight  int64   `json:"after_weight"`
	BeforeTime   float64 `json:"before_time"`
	AfterTime    float64 `json:"after_time"`
	Before       string  `json:"before"` // request ids
	After        string  `json:"after"`
}

// Comparison sets two page loads side by side.
type Comparison struct {
	Before   Page      `json:"before"`
	After    Page      `json:"after"`
	Measures []Measure `json:"measures"`
	Changes  []Change  `json:"changes"`
}

// hashed matches the part of a file name builds put a hash in.
var hashed = regexp.MustCompile(`([.\-_])[0-9a-f]{6,64}([.\-_]|$)`)

// stable names a file the same way across builds.
func stable(r *request) string {
	return r.Host + hashed.ReplaceAllStringFunc(r.path, func(m string) string {
		if !strings.ContainsAny(m, "0123456789") {
			return m // a word made of the letters a to f
		}
		g := hashed.FindStringSubmatch(m)
		return g[1] + "*" + g[2]
	})
}

// PageFor returns the page by id; an empty id is the first page.
func (res *Result) PageFor(id string) (Page, bool) {
	for _, p := range res.Pages {
		if p.ID == id || id == "" {
			return p, true
		}
	}
	return Page{}, false
}

// Match finds the page of res that loads the same address as p, or its
// first one.
func (res *Result) Match(p Page) string {
	path := func(u string) string {
		u, _, _ = strings.Cut(u, "?")
		_, u, _ = strings.Cut(u, "://")
		return strings.TrimPrefix(u, "www.")
	}
	for _, q := range res.Pages {
		if path(q.URL) == path(p.URL) {
			return q.ID
		}
	}
	if len(res.Pages) > 0 {
		return res.Pages[0].ID
	}
	return ""
}

// Compare sets page a of one result beside page b of another. ok is
// false when there is no such page.
func Compare(before *Result, a string, after *Result, b string) (c Comparison, ok bool) {
	pa, ok1 := before.PageFor(a)
	pb, ok2 := after.PageFor(b)
	if !ok1 || !ok2 {
		return Comparison{}, false
	}
	c = Comparison{Before: pa, After: pb, Changes: []Change{}}
	c.Measures = []Measure{
		{"first byte", "ms", pa.FirstByte, pb.FirstByte}, {"unblocked", "ms", pa.Unblocked, pb.Unblocked}, {"DOM ready", "ms", pa.DOMReady, pb.DOMReady},
		{"load", "ms", pa.Load, pb.Load}, {"last request", "ms", pa.Finish, pb.Finish},
		{"requests", "", float64(pa.Requests), float64(pb.Requests)}, {"weight", "bytes", float64(pa.Weight), float64(pb.Weight)},
		{"hosts", "", float64(pa.Hosts), float64(pb.Hosts)},
		{"requests a day later", "", float64(pa.Again + pa.Asked), float64(pb.Again + pb.Asked)}, {"weight a day later", "bytes", float64(pa.AgainWeight), float64(pb.AgainWeight)},
	}
	left := map[string][]*request{}
	for _, r := range before.reqs {
		if r.page.ID == pa.ID {
			left[stable(r)] = append(left[stable(r)], r)
		}
	}
	for _, r := range after.reqs {
		if r.page.ID != pb.ID {
			continue
		}
		k := stable(r)
		var old *request
		if l := left[k]; len(l) > 0 {
			old, left[k] = l[0], l[1:]
		}
		c.Changes = append(c.Changes, change(k, old, r))
	}
	for _, r := range before.reqs {
		if l := left[stable(r)]; r.page.ID == pa.ID && slices.Contains(l, r) {
			c.Changes = append(c.Changes, change(stable(r), r, nil))
		}
	}
	by := func(x Change) int64 {
		d := max(0, x.AfterWeight) - max(0, x.BeforeWeight)
		return max(d, -d)
	}
	slices.SortStableFunc(c.Changes, func(x, y Change) int { return cmp.Compare(by(y), by(x)) })
	return c, true
}

func change(file string, a, b *request) Change {
	c := Change{What: Same, File: file, BeforeWeight: -1, AfterWeight: -1, BeforeTime: -1, AfterTime: -1}
	if a != nil {
		c.Kind, c.Third, c.BeforeWeight, c.BeforeTime, c.Before = a.Kind, a.Third, a.Weight, a.Time, a.ID
	}
	if b != nil {
		c.Kind, c.Third, c.AfterWeight, c.AfterTime, c.After = b.Kind, b.Third, b.Weight, b.Time, b.ID
	}
	switch {
	case a == nil:
		c.What = Added
	case b == nil:
		c.What = Removed
	case math.Abs(float64(a.Weight-b.Weight)) > max(200, 0.05*float64(a.Weight)):
		c.What = Changed
	}
	return c
}
