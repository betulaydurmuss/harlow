package har

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func read(t *testing.T, s string) *Archive {
	t.Helper()
	a, err := Read(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const one = `{"log":{"version":"1.2","creator":{"name":"WebInspector","version":"537.36"},
"pages":[{"startedDateTime":"2026-12-14T09:00:00.000Z","id":"page_1","title":"Home","pageTimings":{"onContentLoad":410.5,"onLoad":null}}],
"entries":[{"pageref":"page_1","startedDateTime":"2026-12-14T11:00:00.250+02:00","time":120.4,
 "request":{"method":"get","url":"https://www.shop.example/a.js?v=2","httpVersion":"http/2.0","headers":[{"name":"cookie","value":"sid=12345678"}]},
 "response":{"status":200,"statusText":"","httpVersion":"h2","headers":[{"name":"Content-Type","value":"text/javascript"},{"name":"set-cookie","value":"a=b"}],
  "content":{"size":5000,"mimeType":"Text/JavaScript; charset=utf-8","text":"secret body"},"redirectURL":"","headersSize":-1,"bodySize":-1,"_transferSize":1800},
 "timings":{"blocked":1.5,"dns":-1,"connect":50,"ssl":30,"send":0.1,"wait":60,"receive":8.8},
 "serverIPAddress":"[2001:db8::1]","connection":"443","_priority":"High","_resourceType":"script",
 "_initiator":{"type":"script","stack":{"callFrames":[],"parent":{"callFrames":[{"url":"https://www.shop.example/"}]}}}}]}}`

func TestReadChrome(t *testing.T) {
	a := read(t, one)
	if a.Version != "1.2" || a.Creator != "WebInspector 537.36" || len(a.Pages) != 1 || len(a.Entries) != 1 {
		t.Fatalf("%+v", a)
	}
	if p := a.Pages[0]; p.DOMReady != 410.5 || p.Load != -1 || p.Title != "Home" {
		t.Errorf("page %+v", p)
	}
	e := a.Entries[0]
	if e.Method != "GET" || e.Proto != "h2" || e.Mime != "text/javascript" || e.Weight != 1800 || e.Size != 5000 || e.IP != "2001:db8::1" || e.CookieBytes != 12 {
		t.Errorf("entry %+v", e)
	}
	if !e.Started.Equal(time.Date(2026, 12, 14, 9, 0, 0, 250e6, time.UTC)) {
		t.Errorf("started %v", e.Started)
	}
	if e.Timings.Connect != 20 || e.Timings.TLS != 30 || e.Timings.DNS != -1 {
		t.Errorf("TLS must not count twice: %+v", e.Timings)
	}
	if e.Initiator != key("https://www.shop.example/") {
		t.Error("the initiator is in the parent stack")
	}
}

func TestReadLoose(t *testing.T) {
	a := read(t, "\xef\xbb\xbf"+`{"x":[1,{"y":2}],"log":{"_v":{"z":1},"pages":null,"entries":[
	{"startedDateTime":"not a date","time":"12.5","request":{"url":"http://a.example/"},"response":{"status":"204","content":null},"timings":null,"connection":7,"serverIPAddress":null},
	{"response":{"status":302,"headers":[{"name":"location","value":"/next#x"}],"headersSize":100,"bodySize":20},"request":{"url":"https://a.example/go"}}]}}`)
	if len(a.Entries) != 2 {
		t.Fatalf("%d entries", len(a.Entries))
	}
	e := a.Entries[0]
	if e.Time != 12.5 || e.Status != 204 || !e.Started.IsZero() || e.Conn != "7" || e.Weight != -1 || e.Size != -1 {
		t.Errorf("%+v", e)
	}
	if e = a.Entries[1]; e.Redirect != key("https://a.example/next") || e.Weight != 120 {
		t.Errorf("redirect or weight wrong: %+v", e)
	}
}

func TestReadRefuses(t *testing.T) {
	for _, s := range []string{"", "[]", "{}", `{"log":`, "<html>", `{"entries":[]}`} {
		if _, err := Read(strings.NewReader(s)); err == nil {
			t.Errorf("%q was read", s)
		} else if s != `{"log":` && !errors.Is(err, ErrFormat) {
			t.Errorf("%q: %v", s, err)
		}
	}
	if _, err := Read(strings.NewReader(one[:len(one)-40])); err == nil || errors.Is(err, ErrFormat) {
		t.Errorf("a cut file is a broken HAR file, have %v", err)
	}
}

func TestLimits(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"log":{"entries":[{}`)
	for range MaxEntries + 4 {
		b.WriteString(",{}")
	}
	b.WriteString("]}}")
	a := read(t, b.String())
	if len(a.Entries) != MaxEntries || a.Dropped != 5 {
		t.Errorf("%d entries, %d dropped", len(a.Entries), a.Dropped)
	}
}

func TestCachedWeighsNothing(t *testing.T) {
	a := read(t, `{"log":{"entries":[{"_fromCache":"disk","response":{"status":200,"bodySize":900}}]}}`)
	if e := a.Entries[0]; e.Weight != 0 || e.Cached != "disk" {
		t.Errorf("%+v", e)
	}
}

func TestSecretsAreNotKept(t *testing.T) {
	a := read(t, `{"log":{"entries":[{"request":{"url":"https://u:pw@a.example/x?id=7&access_token=hush1&tokenizer=ok#id_token=hush2",
	"headers":[{"name":"Authorization","value":"Bearer hush3"},{"name":"Referer","value":"https://a.example/?api_key=hush4"}]},
	"response":{"headers":[{"name":"Set-Cookie","value":"sid=hush5"},{"name":"X-Note","value":"a\u001b[31mb"}]}}]}}`)
	e := a.Entries[0]
	all := e.URL
	for _, h := range append(e.Request, e.Headers...) {
		all += "|" + h.Value
	}
	if strings.Contains(all, "hush") || strings.Contains(all, "pw") || strings.Contains(all, "\x1b") {
		t.Errorf("kept a secret or a control character: %s", all)
	}
	if !strings.Contains(e.URL, "id=7") || !strings.Contains(e.URL, "tokenizer=ok") {
		t.Errorf("hid too much: %s", e.URL)
	}
	if strings.Join(e.Secrets, " ") != "access_token id_token" {
		t.Errorf("secrets %v", e.Secrets)
	}
	if e.Sent("authorization") != "(hidden, 12 bytes)" {
		t.Errorf("have %q", e.Sent("authorization"))
	}
}

func TestMaskURL(t *testing.T) {
	for in, want := range map[string]string{
		"Home":                                   "Home",
		"https://a.example/p?q=1":                "https://a.example/p?q=1",
		"https://a.example/p?X-Amz-Signature=ab": "https://a.example/p?X-Amz-Signature=hidden",
		"/p?session_id=ab&b":                     "/p?session_id=hidden&b",
		"https://a.example/p?sid=":               "https://a.example/p?sid=",
		"https://a.example/u@b":                  "https://a.example/u@b",
		"data:image/png;base64,AAAA":             "data:image/png;base64,...",
		"https://a.example/#top":                 "https://a.example/#top",
	} {
		if got, _ := MaskURL(in); got != want {
			t.Errorf("%s: have %s, want %s", in, got, want)
		}
	}
}

func TestProto(t *testing.T) {
	for in, want := range map[string]string{"HTTP/1.1": "http/1.1", "HTTP/2.0": "h2", "http/2": "h2", "h3-29": "h3", "unknown": "", "": ""} {
		if got := proto(in); got != want {
			t.Errorf("%q: have %q, want %q", in, got, want)
		}
	}
}

func FuzzRead(f *testing.F) {
	f.Add(one)
	f.Add(`{"log":{"entries":[{"time":"NaN","response":{"content":{"size":1e400}}}]}}`)
	f.Fuzz(func(t *testing.T, s string) {
		a, err := Read(strings.NewReader(s))
		if err != nil {
			return
		}
		for _, e := range a.Entries {
			if e.Time < 0 || e.Weight < -1 || strings.ContainsAny(e.URL, "\x1b\n\r") {
				t.Errorf("%+v", e)
			}
		}
	})
}
