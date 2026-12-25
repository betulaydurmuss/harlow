// Package har reads HTTP Archive files as browsers and proxies write
// them. Bodies are skipped, and cookies, credentials and secrets in URLs
// are masked while reading, so they never reach the rest of the program.
package har

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Limits on what is kept of one file.
const (
	// MaxEntries is the most requests kept; the rest are counted.
	MaxEntries = 20000
	// MaxPages is the most pages kept.
	MaxPages = 1000
	// maxText bounds a kept URL or header value.
	maxText = 2000
	// maxHeaders is the most headers kept of one message.
	maxHeaders = 200
)

// ErrFormat means the input is not a HAR file.
var ErrFormat = errors.New("not a HAR file")

// Archive is one HAR file.
type Archive struct {
	Version string
	Creator string
	Browser string
	Pages   []Page
	Entries []Entry
	// Dropped counts requests and pages over the limits.
	Dropped int
}

// Page is one page load the browser recorded.
type Page struct {
	ID      string
	Title   string
	Started time.Time
	// DOMReady and Load are milliseconds after Started, -1 if unknown.
	DOMReady float64
	Load     float64
}

// Header is one header field.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Timings are the phases of a request in milliseconds, -1 for one that
// does not apply. TLS is not counted in Connect, unlike in the file.
type Timings struct {
	Blocked, DNS, Connect, TLS, Send, Wait, Receive float64
}

// Entry is one request with its answer.
type Entry struct {
	Page    string
	Started time.Time
	Time    float64
	Method  string
	// URL is masked; Key tells whole URLs apart without keeping them.
	URL     string
	Key     uint64
	Secrets []string // names of masked query parameters
	Proto   string
	Request []Header
	// CookieBytes is the size of the cookies sent.
	CookieBytes int
	Status      int
	StatusText  string
	Headers     []Header
	Mime        string
	// Size is the length of the decoded body, Weight what crossed the
	// network, headers included; -1 if the file does not tell.
	Size   int64
	Weight int64
	// Redirect is the key of the absolute URL redirected to, 0 for none.
	Redirect uint64
	IP       string
	Conn     string
	Priority string
	Kind     string // the resource type, when the browser gives it
	// InitiatorKind says what caused the request; Initiator is the key of
	// the resource that did, 0 if unknown.
	InitiatorKind string
	Initiator     uint64
	// Cached names the browser cache that answered: memory or disk.
	Cached  string
	Error   string
	Timings Timings
}

// Get returns the first answer header by that name, or "".
func (e *Entry) Get(name string) string { return find(e.Headers, name) }

// Sent returns the first request header by that name, or "".
func (e *Entry) Sent(name string) string { return find(e.Request, name) }

func find(hs []Header, name string) string {
	for _, h := range hs {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// num is a number that files also write as a string, as null, or not at
// all.
type num struct {
	v  float64
	ok bool
}

func (n *num) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	n.v, n.ok = f, err == nil && f < 1e15 && f > -1e15
	return nil
}

func (n num) or(def float64) float64 {
	if !n.ok {
		return def
	}
	return n.v
}

// text is a string that files also write as a number or null.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	switch {
	case len(b) > 0 && b[0] == '"':
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
	case len(b) > 0 && b[0] != '{' && b[0] != '[' && string(b) != "null":
		s = string(b)
	}
	*t = text(s)
	return nil
}

type rawEntry struct {
	Pageref text `json:"pageref"`
	Started text `json:"startedDateTime"`
	Time    num  `json:"time"`
	Request struct {
		Method      text     `json:"method"`
		URL         text     `json:"url"`
		HTTPVersion text     `json:"httpVersion"`
		Headers     []Header `json:"headers"`
	} `json:"request"`
	Response struct {
		Status      num      `json:"status"`
		StatusText  text     `json:"statusText"`
		HTTPVersion text     `json:"httpVersion"`
		Headers     []Header `json:"headers"`
		Content     struct {
			Size num  `json:"size"`
			Mime text `json:"mimeType"`
		} `json:"content"`
		RedirectURL text `json:"redirectURL"`
		HeadersSize num  `json:"headersSize"`
		BodySize    num  `json:"bodySize"`
		Transfer    num  `json:"_transferSize"`
		Error       text `json:"_error"`
	} `json:"response"`
	Timings struct {
		Blocked num `json:"blocked"`
		DNS     num `json:"dns"`
		Connect num `json:"connect"`
		Send    num `json:"send"`
		Wait    num `json:"wait"`
		Receive num `json:"receive"`
		SSL     num `json:"ssl"`
	} `json:"timings"`
	IP        text      `json:"serverIPAddress"`
	Conn      text      `json:"connection"`
	Priority  text      `json:"_priority"`
	Kind      text      `json:"_resourceType"`
	Cached    text      `json:"_fromCache"`
	Initiator initiator `json:"_initiator"`
}

type stack struct {
	Frames []struct {
		URL text `json:"url"`
	} `json:"callFrames"`
	Parent *stack `json:"parent"`
}

type initiator struct {
	Type  text   `json:"type"`
	URL   text   `json:"url"`
	Stack *stack `json:"stack"`
}

// source is the URL of the resource that caused the request.
func (i initiator) source() string {
	if i.URL != "" {
		return string(i.URL)
	}
	for s, n := i.Stack, 0; s != nil && n < 32; s, n = s.Parent, n+1 {
		for _, f := range s.Frames {
			if f.URL != "" {
				return string(f.URL)
			}
		}
	}
	return ""
}

type rawPage struct {
	ID      text `json:"id"`
	Title   text `json:"title"`
	Started text `json:"startedDateTime"`
	Timings struct {
		DOMReady num `json:"onContentLoad"`
		Load     num `json:"onLoad"`
	} `json:"pageTimings"`
}

type app struct {
	Name    text `json:"name"`
	Version text `json:"version"`
}

func (a app) String() string {
	return clip(strings.TrimSpace(string(a.Name) + " " + string(a.Version)))
}

// skip takes any value and keeps nothing.
type skip struct{}

func (skip) UnmarshalJSON([]byte) error { return nil }

var seed = maphash.MakeSeed()

// key tells URLs apart, without their fragments.
func key(u string) uint64 {
	if u == "" {
		return 0
	}
	u, _, _ = strings.Cut(u, "#")
	return maphash.String(seed, u)
}

// Read reads one HAR file. Entries are read one at a time, so a large
// file needs little memory.
func Read(r io.Reader) (*Archive, error) {
	br := bufio.NewReader(r)
	if b, err := br.Peek(3); err == nil && bytes.Equal(b, []byte("\xef\xbb\xbf")) {
		_, _ = br.Discard(3)
	}
	a := &Archive{}
	dec := json.NewDecoder(br)
	found := false
	err := object(dec, func(k string) error {
		if k != "log" {
			return dec.Decode(&skip{})
		}
		found = true
		return object(dec, func(k string) error { return a.log(dec, k) })
	})
	if err != nil {
		if !found {
			return nil, ErrFormat
		}
		return nil, fmt.Errorf("reading HAR: %w", err)
	}
	if !found {
		return nil, ErrFormat
	}
	return a, nil
}

func (a *Archive) log(dec *json.Decoder, k string) error {
	switch k {
	case "version":
		var t text
		err := dec.Decode(&t)
		a.Version = clip(string(t))
		return err
	case "creator", "browser":
		var v app
		if err := dec.Decode(&v); err != nil {
			return err
		}
		if k == "creator" {
			a.Creator = v.String()
		} else {
			a.Browser = v.String()
		}
		return nil
	case "pages":
		return array(dec, func() error {
			var p rawPage
			if err := dec.Decode(&p); err != nil {
				return err
			}
			if len(a.Pages) >= MaxPages {
				a.Dropped++
				return nil
			}
			a.Pages = append(a.Pages, p.page())
			return nil
		})
	case "entries":
		return array(dec, func() error {
			if len(a.Entries) >= MaxEntries {
				a.Dropped++
				return dec.Decode(&skip{})
			}
			var e rawEntry
			if err := dec.Decode(&e); err != nil {
				return err
			}
			a.Entries = append(a.Entries, e.entry())
			return nil
		})
	}
	return dec.Decode(&skip{})
}

// object calls f for each key of the object that comes next; f must read
// the value. A null in its place is an empty object.
func object(dec *json.Decoder, f func(key string) error) error {
	t, err := dec.Token()
	if err != nil || t == nil {
		return err
	}
	if t != json.Delim('{') {
		return fmt.Errorf("want an object, have %v", t)
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		if err := f(k.(string)); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

func array(dec *json.Decoder, f func() error) error {
	t, err := dec.Token()
	if err != nil || t == nil {
		return err
	}
	if t != json.Delim('[') {
		return fmt.Errorf("want a list, have %v", t)
	}
	for dec.More() {
		if err := f(); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

func date(s text) time.Time {
	for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700", "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(l, string(s)); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func (p rawPage) page() Page {
	title, _ := MaskURL(string(p.Title))
	return Page{ID: string(p.ID), Title: clip(title), Started: date(p.Started), DOMReady: known(p.Timings.DOMReady), Load: known(p.Timings.Load)}
}

func known(n num) float64 { return max(-1, n.or(-1)) }

func (r rawEntry) entry() Entry {
	raw := string(r.Request.URL)
	masked, secrets := MaskURL(raw)
	e := Entry{
		Page: string(r.Pageref), Started: date(r.Started), Time: max(0, r.Time.or(0)), Method: strings.ToUpper(clip(string(r.Request.Method))),
		URL: clip(masked), Key: key(raw), Secrets: secrets, Status: int(r.Response.Status.or(0)), StatusText: clip(string(r.Response.StatusText)),
		Size: int64(known(r.Response.Content.Size)), IP: strings.Trim(clip(string(r.IP)), "[]"), Conn: clip(string(r.Conn)), Priority: clip(string(r.Priority)),
		Kind: strings.ToLower(clip(string(r.Kind))), InitiatorKind: clip(string(r.Initiator.Type)), Initiator: key(r.Initiator.source()),
		Cached: clip(string(r.Cached)), Error: clip(string(r.Response.Error)),
	}
	mime, _, _ := strings.Cut(string(r.Response.Content.Mime), ";")
	e.Mime = strings.ToLower(strings.TrimSpace(clip(mime)))
	e.Proto = proto(string(r.Response.HTTPVersion))
	if e.Proto == "" {
		e.Proto = proto(string(r.Request.HTTPVersion))
	}
	for _, h := range r.Request.Headers {
		if strings.EqualFold(h.Name, "Cookie") {
			e.CookieBytes += len(h.Value)
		}
	}
	e.Request, e.Headers = maskHeaders(r.Request.Headers), maskHeaders(r.Response.Headers)
	to := string(r.Response.RedirectURL)
	if to == "" && e.Status >= 300 && e.Status < 400 {
		to = find(r.Response.Headers, "Location")
	}
	if to != "" {
		if base, err := url.Parse(raw); err == nil {
			if u, err := base.Parse(to); err == nil {
				e.Redirect = key(u.String())
			}
		}
	}
	e.Weight = r.weight()
	t := r.Timings
	e.Timings = Timings{known(t.Blocked), known(t.DNS), known(t.Connect), known(t.SSL), known(t.Send), known(t.Wait), known(t.Receive)}
	if x := &e.Timings; x.TLS > 0 && x.Connect >= x.TLS {
		x.Connect -= x.TLS
	}
	return e
}

// weight is what crossed the network: as the browser counted it, or the
// sizes of head and body.
func (r rawEntry) weight() int64 {
	if r.Cached != "" {
		return 0
	}
	if t := r.Response.Transfer; t.ok && t.v >= 0 {
		return int64(t.v)
	}
	body := known(r.Response.BodySize)
	if body < 0 {
		return -1
	}
	return int64(body + max(0, known(r.Response.HeadersSize)))
}

// proto writes a protocol version one way: http/1.1, h2 or h3.
func proto(s string) string {
	switch s = strings.ToLower(clip(strings.TrimSpace(s))); {
	case s == "http/2.0" || s == "http/2" || s == "h2":
		return "h2"
	case s == "http/3.0" || s == "http/3" || strings.HasPrefix(s, "h3"):
		return "h3"
	case s == "unknown":
		return ""
	}
	return s
}

// clip bounds a text and replaces characters that could disturb a
// terminal.
func clip(s string) string {
	if len(s) > maxText {
		s = strings.ToValidUTF8(s[:maxText], "") + "..."
	}
	return clean(s)
}
