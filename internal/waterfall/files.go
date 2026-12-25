package waterfall

import (
	"cmp"
	"slices"
	"strings"
)

// File is one address and how it may be cached.
type File struct {
	Host   string `json:"host"`
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Third  bool   `json:"third"`
	Weight int64  `json:"weight"`
	Keep   string `json:"keep"`
	// Lifetime is in seconds; Said is false when it is a guess.
	Lifetime  float64 `json:"lifetime"`
	Said      bool    `json:"said"`
	Validator bool    `json:"validator"`
	// Again says a visitor asks for it again a day later, and Checked that
	// this only takes a question whether it changed.
	Again   bool `json:"again"`
	Checked bool `json:"checked"`
	// Loads counts downloads, and Cached uses of the browser's copy.
	Loads   int    `json:"loads"`
	Cached  int    `json:"cached"`
	Level   string `json:"level"`
	Request string `json:"request"`
}

// cacheFlags are the findings about caching.
var cacheFlags = []string{"no-lifetime", "short-lifetime", "refetched", "no-validator", "shared-private", "duplicate-request"}

// Files lists the static files of a recording, those that would cost a
// returning visitor most first.
func (res *Result) Files() []File {
	by := map[string]*File{}
	order := []*File{}
	for _, r := range res.reqs {
		if !r.static() || strings.HasPrefix(r.URL, "data:") || r.Status != 200 && r.Status != 304 {
			continue
		}
		f := by[r.Host+r.path]
		if f == nil {
			f = &File{
				Host: r.Host, Path: r.path, Kind: r.Kind, Third: r.Third, Weight: -1, Keep: r.Keep, Lifetime: r.cache.Lifetime.Seconds(), Said: r.cache.Explicit,
				Validator: r.cache.Validator, Request: r.ID,
			}
			f.Again = r.cache.Left().Hours() < 24
			f.Checked = f.Again && r.cache.Validator && !r.cache.NoStore
			by[r.Host+r.path] = f
			order = append(order, f)
		}
		if r.Cached != "" {
			f.Cached++
		} else {
			f.Loads++
			f.Weight = max(f.Weight, r.Weight)
		}
		for _, c := range r.Flags {
			if l := CheckFor(c).Level; slices.Contains(cacheFlags, c) && Rank(l) > Rank(f.Level) {
				f.Level = l
			}
		}
	}
	cost := func(f *File) int {
		switch {
		case f.Checked:
			return 1
		case f.Again:
			return 0
		}
		return 2
	}
	slices.SortStableFunc(order, func(a, b *File) int { return cmp.Or(cost(a)-cost(b), cmp.Compare(b.Weight, a.Weight)) })
	out := make([]File, 0, len(order))
	for _, f := range order {
		out = append(out, *f)
	}
	return out
}
