package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/demo"
	"github.com/betulaydurmuss/harlow/internal/store"
)

func set(t *testing.T) *store.Set {
	t.Helper()
	b, err := budget.Load(strings.NewReader(demo.Budget), "demo.budget")
	if err != nil {
		t.Fatal(err)
	}
	s := store.NewSet(b)
	for _, w := range []func(io.Writer) error{demo.WriteBefore, demo.WriteAfter} {
		var buf bytes.Buffer
		if err := w(&buf); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(&buf, "shop.har", "test"); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func do(h http.Handler, method, url, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
	return w
}

func TestReads(t *testing.T) {
	h := New(Options{Set: set(t)})
	for url, want := range map[string]string{
		"/healthz":                             "ok",
		"/api/meta":                            `"budget":true`,
		"/api/recordings":                      `"requests":93`,
		"/api/recordings/1":                    `"files":[`,
		"/api/recordings/1/request?id=r3":      `"path":[`,
		"/api/recordings/2/draft":              "max-weight",
		"/api/recordings/1/report":             "# Page load audit",
		"/api/recordings/1/report?format=json": `"findings"`,
		"/api/budget":                          "max-first-byte 900ms",
		"/api/checks":                          "render-blocking",
		"/api/compare?before=1&after=2&a=p2":   `"measures":[`,
		"/":                                    "<title>harlow",
	} {
		w := do(h, "GET", url, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d, no %s", url, w.Code, want)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s: no policy header", url)
		}
	}
}

func TestMissing(t *testing.T) {
	h := New(Options{Set: set(t)})
	for url, code := range map[string]int{
		"/api/recordings/9": 404, "/api/recordings/x/request": 404, "/api/recordings/1/request?id=r999": 404, "/api/recordings/9/draft": 404,
		"/api/recordings/9/report": 404, "/api/recordings/1/report?format=xml": 400,
		"/api/compare?before=1&after=9": 404, "/api/compare?before=9&after=1": 404, "/api/compare?before=1&after=2&a=p9": 404, "/api/compare?before=1&after=2&b=p9": 404,
	} {
		if w := do(h, "GET", url, ""); w.Code != code || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", url, w.Code, w.Body)
		}
	}
}

func TestToken(t *testing.T) {
	h := New(Options{Set: set(t), Token: "sesame"})
	if w := do(h, "GET", "/api/meta", ""); w.Code != 401 {
		t.Errorf("without a token: %d", w.Code)
	}
	if w := do(h, "GET", "/api/meta?token=wrong", ""); w.Code != 401 {
		t.Errorf("wrong token: %d", w.Code)
	}
	if w := do(h, "GET", "/api/meta?token=sesame", ""); w.Code != 200 {
		t.Errorf("token in the query: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/api/meta", nil)
	r.Header.Set("Authorization", "Bearer sesame")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Errorf("token in the header: %d", w.Code)
	}
	if w := do(h, "GET", "/", ""); w.Code != 200 {
		t.Errorf("the page itself needs no token: %d", w.Code)
	}
}

func TestUpload(t *testing.T) {
	const tiny = `{"log":{"entries":[{"request":{"url":"https://a.example/"},"response":{"status":200}}]}}`
	h := New(Options{Set: set(t), MaxUpload: 200})
	w := do(h, "POST", "/api/recordings?name=../a%20b.har", tiny)
	var info store.Info
	if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil || w.Code != 201 || info.Name != "a_b.har" || info.ID != "3" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	for body, code := range map[string]int{"hello": 415, `{"log":{"entries":[`: 400, tiny + strings.Repeat(" ", 10) + strings.Repeat("x", 300): 201, `{"log":{"entries":["` + strings.Repeat("x", 300): 413} {
		if w := do(h, "POST", "/api/recordings", body); w.Code != code {
			t.Errorf("%.30q: %d %s", body, w.Code, w.Body)
		}
	}
	if w := do(New(Options{Set: set(t)}), "POST", "/api/recordings", tiny); w.Code != 403 {
		t.Errorf("uploads are off: %d", w.Code)
	}
}

func TestCheckBudget(t *testing.T) {
	h := New(Options{Set: set(t)})
	if w := do(h, "POST", "/api/budget/check", "max-load 3s"); !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Error(w.Body)
	}
	if w := do(h, "POST", "/api/budget/check", "max-load x"); !strings.Contains(w.Body.String(), "budget:1: max-load") {
		t.Error(w.Body)
	}
	if w := do(h, "POST", "/api/budget/check", strings.Repeat("#", 70<<10)); w.Code != 413 {
		t.Error(w.Code)
	}
}

func TestStream(t *testing.T) {
	s := set(t)
	srv := httptest.NewServer(New(Options{Set: s, Heartbeat: 50 * time.Millisecond}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/stream", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	seen := map[string]bool{}
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() && (!seen[": beat"] || !seen["event: recordings"]) {
		if sc.Text() == "event: hello" {
			if _, err := s.Add(strings.NewReader(`{"log":{}}`), "c.har", "x"); err != nil {
				t.Fatal(err)
			}
		}
		seen[sc.Text()] = true
	}
	if !seen["event: recordings"] || !seen[": beat"] {
		t.Errorf("saw %d lines, %v", len(seen), sc.Err())
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{"": "recording", "a.har": "a.har", `C:\x\y z.har`: "y_z.har", "/": "recording"} {
		if got := safeName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if len(safeName(strings.Repeat("a", 200))) != 80 {
		t.Error("too long")
	}
}
