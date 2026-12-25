package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
		"/healthz":                           "ok",
		"/api/meta":                          `"budget":true`,
		"/api/recordings":                    `"requests":93`,
		"/api/recordings/1":                  `"files":[`,
		"/api/recordings/1/request?id=r3":    `"path":[`,
		"/api/recordings/2/draft":            "max-weight",
		"/api/budget":                        "max-first-byte 900ms",
		"/api/checks":                        "render-blocking",
		"/api/compare?before=1&after=2&a=p2": `"measures":[`,
		"/":                                  "<title>harlow",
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
