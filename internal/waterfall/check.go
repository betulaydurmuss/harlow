package waterfall

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/cache"
)

// What a finding is about.
const (
	KindRequest = "request"
	KindPage    = "page"
	KindHost    = "host"
)

// Finding is one thing worth looking at.
type Finding struct {
	Level string `json:"level"`
	Code  string `json:"code"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
	// Subject names what it is about; Ref is its id, or the host's name.
	Subject string `json:"subject"`
	Ref     string `json:"ref"`
	Page    string `json:"page"`
	Detail  string `json:"detail"`
	// Millis and Bytes are roughly what fixing it would save.
	Millis float64 `json:"millis"`
	Bytes  int64   `json:"bytes"`
	// Count is how many requests show it, and Requests some of them.
	Count    int      `json:"count"`
	Requests []string `json:"requests"`

	all []string
}

// Limits of the checks a budget does not set.
const (
	maxFindings = 2000
	// maxSamples is how many requests a finding names.
	maxSamples = 12
	// minCompress is the size below which compression gains little.
	minCompress = 1400
	// textShare is how much of a text compression takes away, about.
	textShare = 0.7
	// minCookies is the size of cookies worth a note on a static file.
	minCookies = 1000
	// minOld is how many requests make an old protocol worth a note.
	minOld = 6
)

// group gathers the requests that show one thing.
type group struct {
	Finding
	reqs []*request
	most int // connections on one page
}

type checker struct {
	b     *budget.Budget
	lim   budget.Thresholds
	pages []*page
	all   []*request
	hosts map[string]*Host
	found map[string]*group
}

func newChecker(b *budget.Budget, pages []*page, all []*request, hosts []*Host) *checker {
	c := &checker{b: b, lim: b.Thresholds(), pages: pages, all: all, hosts: map[string]*Host{}, found: map[string]*group{}}
	for _, h := range hosts {
		c.hosts[h.Host] = h
	}
	return c
}

// hit adds requests to the finding with this code and subject.
func (c *checker) hit(code, kind, ref, subject string, reqs ...*request) *group {
	k := code + "\x00" + ref + "\x00" + subject
	g := c.found[k]
	if g == nil {
		ck := CheckFor(code)
		g = &group{Finding: Finding{Level: ck.Level, Code: code, Title: ck.Title, Kind: kind, Subject: subject, Ref: ref}}
		c.found[k] = g
	}
	for _, r := range reqs {
		if g.Page == "" {
			g.Page = r.page.ID
		}
		g.reqs = append(g.reqs, r)
		if !slices.Contains(r.Flags, code) {
			r.Flags = append(r.Flags, code)
		}
	}
	return g
}

// file adds a request to the finding about its address, whatever the
// query.
func (c *checker) file(code string, r *request) *group {
	k := code + "\x00" + r.Host + r.path
	if g := c.found[k]; g != nil {
		g.reqs = append(g.reqs, r)
		r.Flags = append(r.Flags, code)
		return g
	}
	g := c.hit(code, KindRequest, r.ID, r.Host+r.path, r)
	delete(c.found, code+"\x00"+r.ID+"\x00"+g.Subject)
	c.found[k] = g
	return g
}

// kind adds a request to the finding about its kind of file on its host,
// so that a hundred images make one finding.
func (c *checker) kind(code string, r *request) {
	c.hit(code, KindHost, r.Host, r.Host+" "+r.Kind+" files", r)
}

func (c *checker) host(code string, r *request) *group {
	return c.hit(code, KindHost, r.Host, r.Host, r)
}

func (c *checker) run() {
	for _, r := range c.all {
		c.answer(r)
		c.safety(r)
		c.waiting(r)
		c.keeping(r)
		c.bytes(r)
	}
	c.copies()
	c.outside()
	c.protocols()
	for _, p := range c.pages {
		c.blocking(p)
		c.chain(p)
		c.redirects(p)
		c.reconnects(p)
		c.limits(p)
	}
}

// answer checks that there was one.
func (c *checker) answer(r *request) {
	switch {
	case r.Status >= 500:
		c.file("server-error", r).Detail = strings.TrimSpace(fmt.Sprintf("answered %d %s", r.Status, r.e.StatusText))
	case r.Status >= 400:
		c.file("failed-request", r).Detail = strings.TrimSpace(fmt.Sprintf("answered %d %s", r.Status, r.e.StatusText))
	case r.Status == 0 && r.Cached == "" && !strings.HasPrefix(r.URL, "data:"):
		why := r.e.Error
		if why == "" {
			why = "blocked, cancelled or cut off"
		}
		c.file("failed-request", r).Detail = "no answer: " + why
	}
	if r.Cached == "" && r.Status > 0 && r.Phases.total() == 0 && !strings.HasPrefix(r.URL, "data:") {
		c.hit("no-timing", KindPage, r.page.ID, r.page.Title, r)
	}
}

// safety checks for what should not have been sent or kept this way.
func (c *checker) safety(r *request) {
	if strings.HasPrefix(r.page.URL, "https:") && strings.HasPrefix(r.URL, "http:") && r.Host != "localhost" && !strings.HasPrefix(r.Host, "127.") && (r.parent == nil || r != r.page.doc) && r.Depth > 1 {
		c.file("mixed-content", r).Detail = r.Kind + " asked for over plain HTTP"
	}
	if len(r.e.Secrets) > 0 {
		c.file("secret-in-url", r).Detail = "sends " + strings.Join(slices.Compact(slices.Sorted(slices.Values(r.e.Secrets))), ", ") + " in the query"
	}
	if r.Status == 200 && r.cache.Shared > 0 {
		switch signed := r.e.Sent("Authorization") != ""; {
		case r.e.Get("Set-Cookie") != "" && (r.cache.Public || r.cache.Shared != r.cache.Lifetime || r.cache.Explicit):
			c.file("shared-private", r).Detail = "sets a cookie, and shared caches may keep it " + cache.Span(r.cache.Shared)
		case signed && (r.cache.Public || r.cache.Shared != r.cache.Lifetime):
			c.file("shared-private", r).Detail = "given to a signed-in user, and shared caches may keep it " + cache.Span(r.cache.Shared)
		}
	}
}

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// waiting checks the time before the first byte.
func (c *checker) waiting(r *request) {
	if r.Cached != "" {
		return
	}
	if over := r.Phases.Wait - millis(c.lim.MaxWait); over > 0 && r.e.Kind != "websocket" && r.e.Kind != "eventsource" {
		g := c.file("slow-server", r)
		g.Millis = max(g.Millis, over)
	}
	if over := r.Phases.Queue - millis(c.lim.MaxQueue); over > 0 {
		g := c.host("queued", r)
		g.Millis = max(g.Millis, r.Phases.Queue)
	}
}

// keeping checks how long static files of the site may be cached.
func (c *checker) keeping(r *request) {
	if !r.static() || !r.loaded() || r.Third {
		return
	}
	k := r.cache
	switch {
	case !k.Explicit:
		c.kind("no-lifetime", r)
	case k.Lifetime < c.lim.MinCache:
		c.kind("short-lifetime", r)
	}
	if !k.Validator && !k.NoStore && !k.Immutable {
		c.kind("no-validator", r)
	}
	if r.e.CookieBytes >= minCookies {
		g := c.host("cookie-weight", r)
		g.Bytes += int64(r.e.CookieBytes)
	}
}

// bytes checks for weight that is easily saved.
func (c *checker) bytes(r *request) {
	if !r.loaded() {
		return
	}
	if r.Size >= minCompress && textual(r.Mime) && r.e.Get("Content-Encoding") == "" && len(r.e.Headers) > 0 {
		c.kind("uncompressed", r)
	}
	if n := max(r.Weight, r.Size); r.Kind == Image && n > c.lim.HeavyImage {
		g := c.file("heavy-image", r)
		g.Bytes = max(g.Bytes, n-c.lim.HeavyImage)
		g.Detail = fmt.Sprintf("%s of %s, more than %s", budget.Size(n), orNone(r.Mime, "an unknown type"), budget.Size(c.lim.HeavyImage))
	}
}

func textual(mime string) bool {
	return strings.HasPrefix(mime, "text/") || strings.Contains(mime, "javascript") || strings.Contains(mime, "json") || strings.Contains(mime, "xml")
}

func orNone(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

// copies finds files downloaded twice.
func (c *checker) copies() {
	had := map[uint64]*request{}
	order := slices.Clone(c.all)
	slices.SortStableFunc(order, func(a, b *request) int { return a.e.Started.Compare(b.e.Started) })
	for _, r := range order {
		if !r.loaded() || !r.static() || r.Weight == 0 {
			continue
		}
		p := had[r.e.Key]
		had[r.e.Key] = r
		if p == nil {
			continue
		}
		since := r.e.Started.Sub(p.e.Started)
		code, detail := "", ""
		switch {
		case p.page == r.page:
			code, detail = "duplicate-request", "fetched again "+Millis(millis(since))+" after the first time"
		case since < p.cache.Left():
			code, detail = "refetched", fmt.Sprintf("the copy from %s before was good for %s", Millis(millis(since)), cache.Span(p.cache.Left()))
		default:
			continue
		}
		g := c.file(code, r)
		g.Bytes += max(0, r.Weight)
		if g.Detail == "" {
			g.Detail = detail
		}
	}
}

// outside checks other people's hosts against the budget's list.
func (c *checker) outside() {
	if !c.b.NamesThird() {
		return
	}
	for _, r := range c.all {
		if r.Third && r.Host != "" && !c.b.Allowed(r.Host) {
			g := c.host("unlisted-host", r)
			g.Bytes += max(0, r.Weight)
		}
	}
}

// protocols notes hosts that only speak HTTP/1.
func (c *checker) protocols() {
	by := map[string][]*request{}
	for _, r := range c.all {
		if r.Cached == "" && r.Proto != "" {
			by[r.Host] = append(by[r.Host], r)
		}
	}
	for host, reqs := range by {
		if len(reqs) >= minOld && !slices.ContainsFunc(reqs, func(r *request) bool {
			return !strings.HasPrefix(r.Proto, "http/1") && !strings.HasPrefix(r.Proto, "http/0")
		}) {
			c.hit("old-protocol", KindHost, host, host, reqs...)
		}
	}
}

// blocking checks how long styles and scripts held the first paint.
func (c *checker) blocking(p *page) {
	var reqs []*request
	for _, r := range p.reqs {
		if r.Blocking {
			reqs = append(reqs, r)
		}
	}
	if held := p.Unblocked - p.doc.End(); held > millis(c.lim.MaxBlocking) {
		g := c.hit("render-blocking", KindPage, p.ID, p.Title, reqs...)
		g.Millis = held
		last := slices.MaxFunc(reqs, func(a, b *request) int { return cmp.Compare(a.End(), b.End()) })
		g.Detail = fmt.Sprintf("%s held the page for %s after it arrived, the last one %s", plural(len(reqs), "file"), Millis(held), last.Name)
	}
}

// chain checks how many files had to be found one after another.
func (c *checker) chain(p *page) {
	deep := p.doc
	for _, r := range p.reqs {
		if (p.Load < 0 || r.Start <= p.Load) && r.Kind != Data && r.Depth > deep.Depth {
			deep = r
		}
	}
	var reqs []*request
	var names []string
	for r := deep; r != nil; r = r.parent {
		reqs = append(reqs, r)
		// A redirect is counted by its own check.
		if r.Status < 300 || r.Status >= 400 {
			names = append(names, r.Name)
		}
	}
	if len(names) <= c.lim.MaxDepth {
		return
	}
	slices.Reverse(reqs)
	slices.Reverse(names)
	g := c.hit("deep-chain", KindPage, p.ID, p.Title, reqs...)
	g.Millis = deep.End() - p.doc.End()
	g.Detail = fmt.Sprintf("%s in a row: %s", plural(len(names), "file"), strings.Join(names, " > "))
}

// redirects checks for detours on the way to a file.
func (c *checker) redirects(p *page) {
	for _, r := range p.reqs {
		if r.e.Redirect != 0 && slices.ContainsFunc(p.reqs, func(x *request) bool { return x.parent == r && x.e.Key == r.e.Redirect && x.e.Redirect != 0 }) {
			continue // not the last hop
		}
		if r.e.Redirect == 0 {
			continue
		}
		hops := []*request{r}
		for q := r.parent; q != nil && q.e.Redirect == hops[0].e.Key; q = q.parent {
			hops = append([]*request{q}, hops...)
		}
		if len(hops) < 2 && r.Kind != Document && p.doc.parent != r {
			continue
		}
		g := c.file("redirects", hops[0])
		if len(g.reqs) == 1 {
			for _, h := range hops[1:] {
				g.reqs = append(g.reqs, h)
				h.Flags = append(h.Flags, "redirects")
			}
		}
		took := 0.0
		for _, h := range hops {
			took += h.Time
		}
		g.Millis = max(g.Millis, took)
		g.Detail = fmt.Sprintf("%s before the file, %s", plural(len(hops), "redirect"), Millis(took))
	}
}

// reconnects checks for connections a host should not have needed.
func (c *checker) reconnects(p *page) {
	by := map[string][]*request{}
	for _, r := range p.reqs {
		if r.opened() && r.Host != "" {
			by[r.Host] = append(by[r.Host], r)
		}
	}
	for _, reqs := range by {
		most := 2
		if strings.HasPrefix(reqs[0].Proto, "http/") {
			most = 6
		}
		if len(reqs) <= most {
			continue
		}
		for _, r := range reqs {
			g := c.host("reconnects", r)
			g.Millis += r.Phases.DNS + r.Phases.Connect + r.Phases.TLS
			if g.most < len(reqs) {
				g.most = len(reqs)
				g.Detail = fmt.Sprintf("%d connections on one page where %d would do", len(reqs), most)
			}
		}
	}
}

// limits checks the page against the budget.
func (c *checker) limits(p *page) {
	b := c.b
	if b == nil {
		return
	}
	over := func(name, have, want string) *group {
		p.flags = append(p.flags, "over-budget")
		g := c.hit("over-budget", KindPage, p.ID, p.Title+": "+name)
		g.Page = p.ID
		g.Detail = have + ", the budget is " + want
		return g
	}
	times := func(name string, have float64, limit time.Duration) {
		if limit > 0 && have > millis(limit) {
			over(name, Millis(have), budget.Duration(limit)).Millis = have - millis(limit)
		}
	}
	sizes := func(name string, have, limit int64) {
		if limit > 0 && have > limit {
			over(name, budget.Size(have), budget.Size(limit)).Bytes = have - limit
		}
	}
	counts := func(name string, have, limit int) {
		if limit > 0 && have > limit {
			over(name, strconv.Itoa(have), strconv.Itoa(limit))
		}
	}
	of := func(kind string) int64 {
		for _, s := range p.Kinds {
			if s.Kind == kind {
				return s.Weight
			}
		}
		return 0
	}
	times("load", p.Load, b.MaxLoad)
	times("first byte", p.FirstByte, b.MaxFirstByte)
	counts("requests", p.Requests, b.MaxRequests)
	sizes("weight", p.Weight, b.MaxWeight)
	sizes("scripts", of(Script), b.MaxScript)
	sizes("images", of(Image), b.MaxImage)
	counts("hosts", p.Hosts, b.MaxHosts)
}

// detail writes the details that need every request of the group.
func (c *checker) detail(g *group) {
	n := len(g.reqs)
	switch g.Code {
	case "no-lifetime", "short-lifetime", "no-validator", "uncompressed":
		c.files(g)
	case "slow-server":
		longest := 0.0
		for _, r := range g.reqs {
			longest = max(longest, r.Phases.Wait)
		}
		g.Detail = fmt.Sprintf("%s before the first byte, more than %s", Millis(longest), budget.Duration(c.lim.MaxWait))
	case "queued":
		g.Detail = fmt.Sprintf("%s waited more than %s to be sent, the longest %s", plural(n, "request"), budget.Duration(c.lim.MaxQueue), Millis(g.Millis))
		if h := c.hosts[g.Ref]; h != nil && len(h.Protos) > 0 {
			g.Detail += ", over " + strings.Join(h.Protos, " and ")
		}
	case "cookie-weight":
		g.Detail = fmt.Sprintf("%s of cookies with %s", budget.Size(g.Bytes), plural(n, "static file"))
	case "unlisted-host":
		g.Detail = fmt.Sprintf("%s, %s", plural(n, "request"), budget.Size(g.Bytes))
		if p := g.reqs[0].parent; p != nil {
			g.Detail += ", first asked for by " + orNone(p.Host, "the page") + p.path
		}
	case "old-protocol":
		g.Detail = fmt.Sprintf("%s over %s", plural(n, "request"), g.reqs[0].Proto)
	case "no-timing":
		g.Detail = plural(n, "request") + " without phases"
	}
}

// files writes the detail of a finding about many files, each counted
// once however often it was fetched.
func (c *checker) files(g *group) {
	by := map[string]*request{}
	shortest := time.Duration(-1)
	var weight, size int64
	for _, r := range g.reqs {
		if by[r.path] != nil {
			continue
		}
		by[r.path] = r
		weight += max(0, r.Weight)
		size += max(0, r.Size)
		if shortest < 0 || r.cache.Lifetime < shortest {
			shortest = r.cache.Lifetime
		}
	}
	n := plural(len(by), "file")
	switch g.Code {
	case "no-lifetime":
		g.Bytes = weight
		g.Detail = fmt.Sprintf("%s, %s, without Cache-Control or Expires", n, budget.Size(weight))
	case "short-lifetime":
		g.Bytes = weight
		g.Detail = fmt.Sprintf("%s, %s, the shortest kept %s; want at least %s", n, budget.Size(weight), cache.Span(shortest), cache.Span(c.lim.MinCache))
	case "no-validator":
		g.Detail = n + " with neither ETag nor Last-Modified"
	case "uncompressed":
		g.Bytes = int64(float64(size) * textShare)
		g.Detail = fmt.Sprintf("%s, %s, without Content-Encoding", n, budget.Size(size))
	}
}

// findings writes the details and sorts what was found.
func (c *checker) findings() []Finding {
	order := map[string]int{}
	for i, ck := range Checks {
		order[ck.Code] = i
	}
	out := []Finding{}
	for _, g := range c.found {
		c.detail(g)
		g.Requests, g.all = []string{}, []string{}
		for _, r := range g.reqs {
			g.all = append(g.all, r.ID)
		}
		g.Requests = append(g.Requests, g.all[:min(len(g.all), maxSamples)]...)
		if len(g.reqs) > 0 {
			g.Count = len(g.reqs)
		}
		if h := c.hosts[g.Ref]; g.Kind == KindHost && h != nil {
			h.Flags = append(h.Flags, g.Code)
		}
		out = append(out, g.Finding)
	}
	for _, h := range c.hosts {
		slices.Sort(h.Flags)
		h.Flags = slices.Compact(h.Flags)
	}
	for _, r := range c.all {
		slices.Sort(r.Flags)
	}
	slices.SortFunc(out, func(a, b Finding) int {
		return cmp.Or(Rank(b.Level)-Rank(a.Level), order[a.Code]-order[b.Code], cmp.Compare(b.Millis, a.Millis), cmp.Compare(b.Bytes, a.Bytes),
			cmp.Compare(len(a.Ref), len(b.Ref)), cmp.Compare(a.Ref, b.Ref), cmp.Compare(a.Subject, b.Subject))
	})
	return out[:min(len(out), maxFindings)]
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Millis writes milliseconds the way people read them.
func Millis(ms float64) string {
	switch {
	case ms < 0:
		return "-"
	case ms < 999.5:
		return strconv.FormatFloat(ms, 'f', 0, 64) + "ms"
	case ms < 9950:
		return strconv.FormatFloat(ms/1000, 'f', 1, 64) + "s"
	case ms < 119_500:
		return strconv.FormatFloat(ms/1000, 'f', 0, 64) + "s"
	}
	return strconv.FormatFloat(ms/60_000, 'f', 0, 64) + "m"
}

// Codes lists the codes of the checks, for messages.
func Codes() []string {
	m := map[string]bool{}
	for _, c := range Checks {
		m[c.Code] = true
	}
	return slices.Sorted(maps.Keys(m))
}
