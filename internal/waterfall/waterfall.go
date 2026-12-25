// Package waterfall works out what a recording of page loads shows: when
// each request ran and what it waited for, what caused it, which files
// held the page up, what may be cached, and what is worth fixing.
package waterfall

import (
	"cmp"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/cache"
	"github.com/betulaydurmuss/harlow/internal/har"
)

// Kinds of files.
const (
	Document = "document"
	Style    = "style"
	Script   = "script"
	Image    = "image"
	Font     = "font"
	Data     = "data"
	Media    = "media"
	Other    = "other"
)

// Kinds lists the kinds in the order they are shown.
var Kinds = []string{Document, Style, Script, Image, Font, Data, Media, Other}

// Phases are the parts of a request in milliseconds.
type Phases struct {
	Queue   float64 `json:"queue"`
	DNS     float64 `json:"dns"`
	Connect float64 `json:"connect"`
	TLS     float64 `json:"tls"`
	Send    float64 `json:"send"`
	Wait    float64 `json:"wait"`
	Receive float64 `json:"receive"`
}

func (p Phases) total() float64 {
	return p.Queue + p.DNS + p.Connect + p.TLS + p.Send + p.Wait + p.Receive
}

// Request is one request in a waterfall. Times are in milliseconds, Start
// after the page's own start.
type Request struct {
	ID       string  `json:"id"`
	Page     string  `json:"page"`
	Start    float64 `json:"start"`
	Time     float64 `json:"time"`
	Phases   Phases  `json:"phases"`
	Method   string  `json:"method"`
	URL      string  `json:"url"`
	Host     string  `json:"host"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Mime     string  `json:"mime"`
	Status   int     `json:"status"`
	Proto    string  `json:"proto"`
	Priority string  `json:"priority,omitempty"`
	// Weight is what crossed the network and Size the decoded body; -1 if
	// the file does not tell.
	Weight int64  `json:"weight"`
	Size   int64  `json:"size"`
	Cached string `json:"cached,omitempty"`
	Third  bool   `json:"third"`
	// Blocking says the page could not paint before it, and Critical that
	// it is on the chain that ended last.
	Blocking bool `json:"blocking"`
	Critical bool `json:"critical"`
	// Parent is the request that caused this one, Depth its distance from
	// the page's first request, which has depth 1.
	Parent string   `json:"parent,omitempty"`
	Depth  int      `json:"depth"`
	Keep   string   `json:"keep"`
	Level  string   `json:"level"`
	Flags  []string `json:"flags"`
}

// End is when the request was done.
func (r *Request) End() float64 { return r.Start + r.Time }

// request is a Request with what is needed to work on it.
type request struct {
	Request
	e      *har.Entry
	path   string
	parent *request
	page   *page
	cache  cache.Policy
}

// Page is one page load.
type Page struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
	Started  time.Time `json:"started"`
	Requests int       `json:"requests"`
	Weight   int64     `json:"weight"`
	Size     int64     `json:"size"`
	Hosts    int       `json:"hosts"`
	Third    int       `json:"third"`
	// Milliseconds after the start: the first byte of the document, the
	// last file that blocked painting, the browser's own two events, and
	// the end of the last request. -1 if unknown.
	FirstByte float64 `json:"first_byte"`
	Unblocked float64 `json:"unblocked"`
	DOMReady  float64 `json:"dom_ready"`
	Load      float64 `json:"load"`
	Finish    float64 `json:"finish"`
	Kinds     []Share `json:"kinds"`
	// Chain is the critical chain, oldest first.
	Chain []string `json:"chain"`
	// AgainWeight is what a visitor would download again a day later, in
	// Again requests; Asked counts those only checked for changes.
	AgainWeight int64  `json:"again_weight"`
	Again       int    `json:"again"`
	Asked       int    `json:"asked"`
	Level       string `json:"level"`
}

// Share is one kind's part of a page.
type Share struct {
	Kind     string `json:"kind"`
	Requests int    `json:"requests"`
	Weight   int64  `json:"weight"`
}

type page struct {
	Page
	reqs  []*request
	doc   *request
	flags []string
}

// Host is one server name and how it did.
type Host struct {
	Host        string   `json:"host"`
	Third       bool     `json:"third"`
	Requests    int      `json:"requests"`
	Cached      int      `json:"cached"`
	Weight      int64    `json:"weight"`
	Protos      []string `json:"protos"`
	IPs         []string `json:"ips"`
	Connections int      `json:"connections"`
	// Connecting is the time spent on lookups and handshakes, all
	// connections together.
	Connecting float64 `json:"connecting"`
	Wait       float64 `json:"wait"` // median
	MaxWait    float64 `json:"max_wait"`
	Queue      float64 `json:"queue"` // longest
	// Level is the worst of the host and its requests, Flags the findings
	// about the host itself.
	Level string   `json:"level"`
	Flags []string `json:"flags"`
}

// Summary counts a recording.
type Summary struct {
	Pages    int   `json:"pages"`
	Requests int   `json:"requests"`
	Dropped  int   `json:"dropped"`
	Hosts    int   `json:"hosts"`
	Weight   int64 `json:"weight"`
	Size     int64 `json:"size"`
	Cached   int   `json:"cached"`
	Third    int   `json:"third"`
	// ThirdWeight is the part of Weight from outside hosts.
	ThirdWeight int64 `json:"third_weight"`
	Bad         int   `json:"bad"`
	Warn        int   `json:"warn"`
	Info        int   `json:"info"`
}

// Result is a recording worked out. It does not change.
type Result struct {
	Summary  Summary   `json:"summary"`
	Pages    []Page    `json:"pages"`
	Requests []Request `json:"requests"`
	Hosts    []Host    `json:"hosts"`
	Findings []Finding `json:"findings"`

	reqs []*request
}

// Analyze works out a recording against a budget, which may be nil.
func Analyze(a *har.Archive, b *budget.Budget) *Result {
	pages := split(a)
	all := []*request{}
	for _, p := range pages {
		p.link(b)
		p.measure()
		all = append(all, p.reqs...)
	}
	for i, r := range all {
		r.ID = "r" + strconv.Itoa(i+1)
	}
	hosts := gather(all)
	c := newChecker(b, pages, all, hosts)
	c.run()
	res := &Result{Pages: []Page{}, Requests: []Request{}, Hosts: []Host{}, Findings: c.findings(), reqs: all}
	s := &res.Summary
	s.Pages, s.Requests, s.Dropped, s.Hosts = len(pages), len(all), a.Dropped, len(hosts)
	for _, p := range pages {
		p.finish()
		res.Pages = append(res.Pages, p.Page)
	}
	for _, r := range all {
		if r.parent != nil {
			r.Parent = r.parent.ID
		}
		r.Level = worst(r.Flags)
		s.Weight += max(0, r.Weight)
		s.Size += max(0, r.Size)
		if r.Cached != "" {
			s.Cached++
		}
		if r.Third {
			s.Third++
			s.ThirdWeight += max(0, r.Weight)
		}
		res.Requests = append(res.Requests, r.Request)
	}
	for _, h := range hosts {
		codes := slices.Clone(h.Flags)
		for _, r := range all {
			if r.Host == h.Host {
				codes = append(codes, r.Flags...)
			}
		}
		h.Level = worst(codes)
		res.Hosts = append(res.Hosts, *h)
	}
	for _, f := range res.Findings {
		switch f.Level {
		case Bad:
			s.Bad++
		case Warn:
			s.Warn++
		default:
			s.Info++
		}
	}
	return res
}

// split sorts the requests into the pages they belong to. A request that
// names no page belongs to the last one started before it, and a file
// without pages is taken as one.
func split(a *har.Archive) []*page {
	order := make([]*har.Entry, 0, len(a.Entries))
	for i := range a.Entries {
		order = append(order, &a.Entries[i])
	}
	slices.SortStableFunc(order, func(x, y *har.Entry) int { return x.Started.Compare(y.Started) })
	from := slices.Clone(a.Pages)
	if len(from) == 0 {
		from = []har.Page{{DOMReady: -1, Load: -1}}
	}
	slices.SortStableFunc(from, func(x, y har.Page) int { return x.Started.Compare(y.Started) })
	pages := make([]*page, len(from))
	byID := map[string]*page{}
	for i, p := range from {
		pages[i] = &page{Page: Page{Title: p.Title, Started: p.Started, DOMReady: p.DOMReady, Load: p.Load}}
		if p.ID != "" && byID[p.ID] == nil {
			byID[p.ID] = pages[i]
		}
	}
	for _, e := range order {
		p := byID[e.Page]
		if p == nil {
			p = pages[0]
			for _, q := range pages {
				if !q.Started.After(e.Started) {
					p = q
				}
			}
		}
		p.reqs = append(p.reqs, newRequest(e))
	}
	pages = slices.DeleteFunc(pages, func(p *page) bool { return len(p.reqs) == 0 })
	for i, p := range pages {
		p.ID = "p" + strconv.Itoa(i+1)
		if first := p.reqs[0].e.Started; p.Started.IsZero() || first.Before(p.Started) {
			p.Started = first
		}
	}
	return pages
}

func newRequest(e *har.Entry) *request {
	t := e.Timings
	r := &request{e: e, cache: cache.Read(e.Get)}
	r.Phases = Phases{max(0, t.Blocked), max(0, t.DNS), max(0, t.Connect), max(0, t.TLS), max(0, t.Send), max(0, t.Wait), max(0, t.Receive)}
	r.Request = Request{
		Time: e.Time, Phases: r.Phases, Method: e.Method, URL: e.URL, Mime: e.Mime, Status: e.Status, Proto: e.Proto, Priority: e.Priority,
		Weight: e.Weight, Size: e.Size, Cached: e.Cached, Keep: r.cache.String(), Flags: []string{},
	}
	if r.Time == 0 {
		r.Time = r.Phases.total()
	}
	r.path = e.URL
	if u, err := url.Parse(e.URL); err == nil {
		r.Host = strings.ToLower(u.Hostname())
		r.path = u.Path
	}
	if r.Name = path.Base(r.path); r.Name == "." || r.Name == "/" {
		r.Name = "/"
	}
	r.Kind = kind(e, r.path)
	return r
}

// kind tells what a file is: as the browser says, or else from its type
// and name.
func kind(e *har.Entry, p string) string {
	switch e.Kind {
	case "document", "script", "image", "font", "media", "other":
		if e.Kind != "other" || e.Mime == "" {
			return e.Kind
		}
	case "stylesheet":
		return Style
	case "xhr", "fetch", "websocket", "eventsource", "preflight", "ping":
		return Data
	}
	m := e.Mime
	switch {
	case strings.Contains(m, "html"):
		return Document
	case m == "text/css":
		return Style
	case strings.Contains(m, "javascript") || strings.Contains(m, "ecmascript"):
		return Script
	case strings.HasPrefix(m, "image/"):
		return Image
	case strings.HasPrefix(m, "font/") || strings.Contains(m, "font-"):
		return Font
	case strings.HasPrefix(m, "audio/") || strings.HasPrefix(m, "video/"):
		return Media
	case strings.Contains(m, "json") || strings.Contains(m, "xml"):
		return Data
	}
	switch path.Ext(p) {
	case ".css":
		return Style
	case ".js", ".mjs":
		return Script
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".ico":
		return Image
	case ".woff", ".woff2", ".ttf", ".otf":
		return Font
	}
	return Other
}

// static reports whether the file is the same for every visitor.
func (r *request) static() bool {
	return r.Kind == Style || r.Kind == Script || r.Kind == Image || r.Kind == Font || r.Kind == Media
}

// loaded reports whether the request brought a whole file over the
// network.
func (r *request) loaded() bool {
	return r.Method == http.MethodGet && r.Status == 200 && r.Cached == "" && !strings.HasPrefix(r.URL, "data:")
}

// opened reports whether the request had to open a connection.
func (r *request) opened() bool { return r.Phases.Connect > 0 || r.Phases.TLS > 0 }

// link finds what caused each request, which are outside ones, and which
// the page could not paint without.
func (p *page) link(b *budget.Budget) {
	for _, r := range p.reqs {
		r.page, r.Page = p, p.ID
		r.Start = max(0, float64(r.e.Started.Sub(p.Started))/float64(time.Millisecond))
		if p.doc == nil && r.Kind == Document && (r.Status < 300 || r.Status >= 400) {
			p.doc = r
		}
	}
	if p.doc == nil {
		p.doc = p.reqs[0]
	}
	home := org(p.doc.Host)
	seen, redirected := map[uint64]*request{}, map[uint64]*request{}
	for i, r := range p.reqs {
		if b.NamesFirst() {
			r.Third = !b.First(r.Host)
		} else {
			r.Third = org(r.Host) != home
		}
		switch {
		case redirected[r.e.Key] != nil:
			r.parent = redirected[r.e.Key]
			delete(redirected, r.e.Key)
		case i == 0 || r == p.doc:
		case seen[r.e.Initiator] != nil && r.e.Initiator != 0:
			r.parent = seen[r.e.Initiator]
		case r.Start >= p.doc.Start:
			r.parent = p.doc
		}
		r.Depth = 1
		if r.parent != nil {
			r.Depth = r.parent.Depth + 1
		}
		seen[r.e.Key] = r
		if r.e.Redirect != 0 {
			redirected[r.e.Redirect] = r
		}
		r.Blocking = r != p.doc && p.blocks(r)
	}
}

// blocks reports whether the browser waited for r before it painted.
// Chrome gives scripts that do not block, such as deferred ones, a low
// priority; without priorities only style sheets are certain.
func (p *page) blocks(r *request) bool {
	if r.Status >= 400 || r.Status == 0 || p.DOMReady >= 0 && r.Start > p.DOMReady {
		return false
	}
	switch r.Kind {
	case Style:
		return r.Priority == "" || r.Priority == "VeryHigh" || r.Priority == "High"
	case Script:
		return (r.Priority == "VeryHigh" || r.Priority == "High") && r.e.InitiatorKind != "script"
	}
	return false
}

// measure sums up the page.
func (p *page) measure() {
	p.URL = p.doc.URL
	if p.Title == "" {
		p.Title = p.URL
	}
	hosts := map[string]bool{}
	shares := map[string]*Share{}
	last := p.doc
	for _, r := range p.reqs {
		p.Requests++
		p.Weight += max(0, r.Weight)
		p.Size += max(0, r.Size)
		p.Finish = max(p.Finish, r.End())
		hosts[r.Host] = true
		if r.Third {
			p.Third++
		}
		s := shares[r.Kind]
		if s == nil {
			s = &Share{Kind: r.Kind}
			shares[r.Kind] = s
		}
		s.Requests++
		s.Weight += max(0, r.Weight)
		if r.Blocking && r.End() > last.End() {
			last = r
		}
		p.revisit(r)
	}
	p.Hosts = len(hosts)
	p.FirstByte = p.doc.End() - p.doc.Phases.Receive
	p.Unblocked = last.End()
	p.Kinds = []Share{}
	for _, k := range Kinds {
		if s := shares[k]; s != nil {
			p.Kinds = append(p.Kinds, *s)
		}
	}
	for r := last; r != nil; r = r.parent {
		r.Critical = true
	}
}

// revisit counts what r costs a visitor who comes back a day later.
func (p *page) revisit(r *request) {
	if r.Method != http.MethodGet || r.Status != 200 && r.Status != 304 || r.cache.Left() >= 24*time.Hour || strings.HasPrefix(r.URL, "data:") {
		return
	}
	if r.cache.Validator && !r.cache.NoStore && r.static() {
		p.Asked++
		return
	}
	p.Again++
	p.AgainWeight += max(0, r.Weight)
}

// finish fills in what needs the requests' ids and the findings.
func (p *page) finish() {
	p.Chain = []string{}
	codes := slices.Clone(p.flags)
	for _, r := range p.reqs {
		if r.Critical {
			p.Chain = append(p.Chain, r.ID)
		}
		codes = append(codes, r.Flags...)
	}
	p.Level = worst(codes)
}

// gather sums up the hosts, heaviest first.
func gather(all []*request) []*Host {
	by := map[string]*Host{}
	waits := map[string][]float64{}
	out := []*Host{}
	for _, r := range all {
		if r.Host == "" {
			continue
		}
		h := by[r.Host]
		if h == nil {
			h = &Host{Host: r.Host, Third: r.Third, Protos: []string{}, IPs: []string{}, Flags: []string{}}
			by[r.Host] = h
			out = append(out, h)
		}
		h.Requests++
		h.Weight += max(0, r.Weight)
		if r.Cached != "" {
			h.Cached++
			continue
		}
		if r.Proto != "" && !slices.Contains(h.Protos, r.Proto) {
			h.Protos = append(h.Protos, r.Proto)
		}
		if ip, err := netip.ParseAddr(r.e.IP); err == nil && !slices.Contains(h.IPs, ip.String()) {
			h.IPs = append(h.IPs, ip.String())
		}
		if r.opened() {
			h.Connections++
			h.Connecting += r.Phases.DNS + r.Phases.Connect + r.Phases.TLS
		}
		if r.Phases.Wait > 0 {
			waits[r.Host] = append(waits[r.Host], r.Phases.Wait)
		}
		h.MaxWait = max(h.MaxWait, r.Phases.Wait)
		h.Queue = max(h.Queue, r.Phases.Queue)
	}
	for _, h := range out {
		slices.Sort(h.Protos)
		h.Wait = median(waits[h.Host])
	}
	slices.SortStableFunc(out, func(a, b *Host) int { return cmp.Or(cmp.Compare(b.Weight, a.Weight), cmp.Compare(a.Host, b.Host)) })
	return out
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[(len(v)-1)/2]
}

// worst returns the highest level among codes.
func worst(codes []string) string {
	out := ""
	for _, c := range codes {
		if l := CheckFor(c).Level; Rank(l) > Rank(out) {
			out = l
		}
	}
	return out
}

// org is a rough guess at the registered domain of a host: the last two
// labels, or three when the second to last is a short generic one, as in
// example.co.uk.
func org(host string) string {
	if _, err := netip.ParseAddr(host); err == nil {
		return host
	}
	l := strings.Split(host, ".")
	n := 2
	if len(l) >= 3 && len(l[len(l)-1]) == 2 {
		switch l[len(l)-2] {
		case "co", "com", "org", "net", "ac", "gov", "edu", "gen", "bel", "ne", "or":
			n = 3
		}
	}
	return strings.Join(l[max(0, len(l)-n):], ".")
}

// Detail is one request in full.
type Detail struct {
	Request
	At            time.Time    `json:"at"`
	IP            string       `json:"ip"`
	Conn          string       `json:"conn"`
	StatusText    string       `json:"status_text"`
	Error         string       `json:"error,omitempty"`
	InitiatorKind string       `json:"initiator_kind"`
	Lifetime      float64      `json:"lifetime"` // seconds
	Age           float64      `json:"age"`
	Validator     bool         `json:"validator"`
	Sent          []har.Header `json:"sent"`
	Headers       []har.Header `json:"headers"`
	// Path leads from the page's first request to this one.
	Path     []Request `json:"path"`
	Findings []Finding `json:"findings"`
}

// Request returns one request in full.
func (res *Result) Request(id string) (Detail, bool) {
	i := slices.IndexFunc(res.reqs, func(r *request) bool { return r.ID == id })
	if i < 0 {
		return Detail{}, false
	}
	r := res.reqs[i]
	d := Detail{
		Request: r.Request, At: r.e.Started, IP: r.e.IP, Conn: r.e.Conn, StatusText: r.e.StatusText, Error: r.e.Error, InitiatorKind: r.e.InitiatorKind,
		Lifetime: r.cache.Lifetime.Seconds(), Age: r.cache.Age.Seconds(), Validator: r.cache.Validator, Sent: r.e.Request, Headers: r.e.Headers,
		Path: []Request{}, Findings: []Finding{},
	}
	for q := r; q != nil; q = q.parent {
		d.Path = append(d.Path, q.Request)
	}
	slices.Reverse(d.Path)
	for _, f := range res.Findings {
		if slices.Contains(f.all, id) {
			d.Findings = append(d.Findings, f)
		}
	}
	return d, true
}
