// Package demo makes up recordings of a small shop before and after its
// pages were tidied up. A simple model of a browser loads each page, with
// its limits on connections and its cache, and writes down what happened
// as a HAR file. All hosts and addresses are reserved for documentation.
package demo

import (
	"cmp"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// file is something a page loads.
type file struct {
	url    string
	by     string // the URL that asks for it; empty for the page itself
	size   int    // decoded
	packed bool   // sent compressed
	wait   float64
	// after is the time between the asking file and the request.
	after float64
	// prio is the browser's priority; blocking files hold DOM ready.
	prio     string
	kind     string
	mime     string
	keep     string // Cache-Control
	etag     bool
	cookie   int
	status   int
	redirect string
	headers  []string // "Name: value"
	sent     []string
	// again makes the browser ignore its copy, and bare leaves out the
	// timings.
	again bool
	bare  bool
	late  bool // does not hold the load event
}

// host is a server the files come from.
type host struct {
	ip    string
	proto string
	rtt   float64
	// close makes the server end the connection after each answer.
	close bool
}

type visit struct {
	title string
	files []file
}

// site is one state of the shop.
type site struct {
	start  time.Time
	hosts  map[string]host
	visits []visit
}

// kept is a copy in the browser's cache.
type kept struct {
	until time.Time
	etag  bool
}

// conn is one connection to a server.
type conn struct {
	id   int
	free float64 // when it can carry the next request
}

type browser struct {
	s      site
	cache  map[string]kept
	conns  int
	pages  []any
	record []any
}

type object = map[string]any

// jitter varies a number by up to a tenth, the same way each time.
func jitter(v float64, key string) float64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return v * (0.9 + float64(h.Sum32()%200)/1000)
}

func round(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

func hostOf(url string) string {
	_, rest, _ := strings.Cut(url, "://")
	h, _, _ := strings.Cut(rest, "/")
	return h
}

// task is a file the browser has found.
type task struct {
	f  file
	at float64
}

// load records one page.
func (b *browser) load(n int, v visit, start time.Time) {
	id := "page_" + strconv.Itoa(n+1)
	pool := map[string][]*conn{}
	todo := []task{{f: v.files[0]}}
	ready, load := 0.0, 0.0
	for len(todo) > 0 {
		slices.SortStableFunc(todo, func(x, y task) int { return cmp.Compare(x.at, y.at) })
		t := todo[0]
		todo = todo[1:]
		end := b.fetch(id, t, start, pool)
		if t.f.kind == "document" || t.f.prio == "VeryHigh" || t.f.prio == "High" && t.f.kind == "script" {
			ready = max(ready, end)
		}
		if !t.f.late {
			load = max(load, end)
		}
		for _, f := range v.files[1:] {
			if f.by == t.f.url {
				todo = append(todo, task{f, end + f.after})
			}
		}
	}
	b.pages = append(b.pages, object{
		"id": id, "title": v.title, "startedDateTime": start.Format(time.RFC3339Nano),
		"pageTimings": object{"onContentLoad": round(ready + 35), "onLoad": round(load + 20)},
	})
}

// fetch records one request and returns when it was done.
func (b *browser) fetch(page string, t task, start time.Time, pool map[string][]*conn) float64 {
	f := t.f
	name := hostOf(f.url)
	h := b.s.hosts[name]
	at := start.Add(time.Duration(t.at * float64(time.Millisecond)))
	if f.status == 0 {
		f.status = 200
	}
	copied, have := b.cache[f.url]
	if have && !f.again && at.Before(copied.until) {
		b.write(page, f, h, at, phases{blocked: 0.4, wait: 0.6, receive: 0.8}, 0, 0, "disk")
		return t.at + 1.8
	}
	weight := f.size
	if f.packed {
		weight = f.size * 3 / 10
	}
	if have && copied.etag && !f.again && f.status == 200 {
		f.status, weight = 304, 0
	}
	var p phases
	c, opened := b.connect(pool, name, h, t.at)
	p.blocked = max(0, c.free-t.at) + 0.6
	if opened {
		p.dns, p.connect = jitter(14, name), h.rtt
		if strings.HasPrefix(f.url, "https:") {
			p.tls = h.rtt * 1.6
		}
	}
	p.send = 0.3
	p.wait = h.rtt + jitter(f.wait, f.url+page)
	p.receive = 0.5 + float64(weight)/1250 // about 10 Mbit/s
	end := t.at + p.total()
	switch h.proto {
	case "h2":
		// Only the handshake keeps others waiting.
		c.free = t.at + p.blocked + p.dns + p.connect + p.tls
	default:
		c.free = end
	}
	b.write(page, f, h, at, p, c.id, weight, "")
	if life, ok := maxAge(f.keep); ok && f.status == 200 {
		b.cache[f.url] = kept{start.Add(time.Duration(end)*time.Millisecond + life), f.etag}
	}
	return end
}

// connect picks a connection to a host, or opens one: a browser keeps to
// one per host over HTTP/2 and to six over HTTP/1.1.
func (b *browser) connect(pool map[string][]*conn, name string, h host, at float64) (*conn, bool) {
	list := pool[name]
	if h.proto == "h2" && len(list) > 0 {
		return list[0], false
	}
	for _, c := range list {
		if c.free <= at && !h.close {
			return c, false
		}
	}
	if len(list) >= 6 {
		c := slices.MinFunc(list, func(x, y *conn) int { return cmp.Compare(x.free, y.free) })
		return c, h.close
	}
	b.conns++
	c := &conn{id: 4000 + b.conns}
	pool[name] = append(list, c)
	return c, true
}

func maxAge(keep string) (time.Duration, bool) {
	if strings.Contains(keep, "no-store") {
		return 0, false
	}
	_, v, ok := strings.Cut(keep, "max-age=")
	if !ok {
		return 0, true
	}
	v, _, _ = strings.Cut(v, ",")
	n, err := strconv.Atoi(v)
	return time.Duration(n) * time.Second, err == nil
}

type phases struct{ blocked, dns, connect, tls, send, wait, receive float64 }

func (p phases) total() float64 {
	return p.blocked + p.dns + p.connect + p.tls + p.send + p.wait + p.receive
}

// headers turns "Name: value" lines into what HAR files hold.
func headers(lines []string) []any {
	out := []any{}
	for _, l := range lines {
		k, v, _ := strings.Cut(l, ": ")
		out = append(out, object{"name": k, "value": v})
	}
	return out
}

func (b *browser) write(page string, f file, h host, at time.Time, p phases, conn, weight int, cached string) {
	sent := append([]string{"Accept-Encoding: gzip, br", "User-Agent: harlow-demo"}, f.sent...)
	if f.by != "" {
		sent = append(sent, "Referer: "+strings.SplitN(f.by, "?", 2)[0])
	}
	if f.cookie > 0 {
		sent = append(sent, "Cookie: session=demo; seen="+strings.Repeat("x", f.cookie))
	}
	got := append([]string{"Date: " + at.Format("Mon, 02 Jan 2006 15:04:05 GMT"), "Content-Type: " + f.mime}, f.headers...)
	if f.keep != "" {
		got = append(got, "Cache-Control: "+f.keep)
	}
	if f.etag {
		got = append(got, fmt.Sprintf(`ETag: "%x"`, len(f.url)*7919+f.size))
	}
	if f.packed {
		got = append(got, "Content-Encoding: br")
	}
	if f.redirect != "" {
		got = append(got, "Location: "+f.redirect)
	}
	size, head := f.size, 240
	if f.status == 304 || cached != "" {
		head = 120
	}
	kind := object{"type": "parser", "url": f.by}
	switch {
	case f.by == "":
		kind = object{"type": "other"}
	case strings.HasSuffix(strings.SplitN(f.by, "?", 2)[0], ".js"):
		kind = object{"type": "script", "stack": object{"callFrames": []any{object{"functionName": "load", "url": f.by, "lineNumber": 1}}}}
	}
	timings := object{
		"blocked": round(p.blocked), "dns": -1, "connect": -1, "ssl": -1,
		"send": round(p.send), "wait": round(p.wait), "receive": round(p.receive),
	}
	if p.connect > 0 {
		timings["dns"], timings["connect"] = round(p.dns), round(p.connect+p.tls)
		if p.tls > 0 {
			timings["ssl"] = round(p.tls)
		}
	}
	total := round(p.total())
	if f.bare {
		timings = object{"send": 0, "wait": 0, "receive": 0}
		total = 0
	}
	res := object{
		"status": f.status, "statusText": status[f.status], "httpVersion": h.proto, "headers": headers(got), "cookies": []any{},
		"content": object{"size": size, "mimeType": f.mime}, "redirectURL": f.redirect, "headersSize": -1, "bodySize": weight,
		"_transferSize": weight + head,
	}
	e := object{
		"pageref": page, "startedDateTime": at.Format(time.RFC3339Nano), "time": total, "timings": timings, "cache": object{},
		"request": object{
			"method": "GET", "url": f.url, "httpVersion": h.proto, "headers": headers(sent), "cookies": []any{}, "queryString": []any{},
			"headersSize": -1, "bodySize": 0,
		},
		"response": res, "serverIPAddress": h.ip, "connection": strconv.Itoa(conn),
		"_initiator": kind, "_priority": f.prio, "_resourceType": f.kind,
	}
	if cached != "" {
		e["_fromCache"] = cached
		res["_transferSize"] = 0
		delete(e, "connection")
	}
	b.record = append(b.record, e)
}

var status = map[int]string{200: "OK", 301: "Moved Permanently", 304: "Not Modified", 404: "Not Found", 500: "Internal Server Error"}

// write records every visit of a site as one HAR file.
func (s site) write(w io.Writer) error {
	b := &browser{s: s, cache: map[string]kept{}}
	for i, v := range s.visits {
		b.load(i, v, s.start.Add(time.Duration(i)*25*time.Second))
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	return enc.Encode(object{"log": object{
		"version": "1.2", "creator": object{"name": "harlow demo", "version": "1"}, "browser": object{"name": "Model browser", "version": "1"},
		"pages": b.pages, "entries": b.record,
	}})
}
