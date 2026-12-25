// Package server hosts the panel: a JSON API over the loaded recordings,
// the budget and the catalog of checks, a stream that says when a
// recording is added, an upload endpoint and the embedded page.
package server

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/har"
	"github.com/betulaydurmuss/harlow/internal/report"
	"github.com/betulaydurmuss/harlow/internal/store"
	"github.com/betulaydurmuss/harlow/internal/waterfall"
)

// Meta describes the running instance to the panel.
type Meta struct {
	Version string    `json:"version"`
	Started time.Time `json:"started"`
	Mode    string    `json:"mode"`
}

// Options configure New.
type Options struct {
	Set *store.Set
	Log *slog.Logger
	// Token, when set, must accompany every API request as a bearer token
	// or a token query parameter.
	Token     string
	Meta      Meta
	Heartbeat time.Duration
	// MaxUpload bounds an uploaded file; uploads are refused when 0.
	MaxUpload int64
}

// Server is an http.Handler.
type Server struct {
	opt Options
	mux *http.ServeMux
}

// New wires the routes.
func New(opt Options) *Server {
	if opt.Heartbeat <= 0 {
		opt.Heartbeat = 15 * time.Second
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	s := &Server{opt: opt, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	s.mux.Handle("GET /api/meta", s.guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Meta
			Uploads    bool         `json:"uploads"`
			Budget     bool         `json:"budget"`
			Recordings []store.Info `json:"recordings"`
		}{s.opt.Meta, s.opt.MaxUpload > 0, s.opt.Set.Budget() != nil, s.opt.Set.Infos()})
	}))
	s.mux.Handle("GET /api/recordings", s.guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.opt.Set.Infos())
	}))
	s.mux.Handle("POST /api/recordings", s.guard(s.upload))
	s.mux.Handle("GET /api/recordings/{id}", s.guard(s.view))
	s.mux.Handle("GET /api/recordings/{id}/request", s.guard(s.request))
	s.mux.Handle("GET /api/recordings/{id}/draft", s.guard(s.draft))
	s.mux.Handle("GET /api/recordings/{id}/report", s.guard(s.report))
	s.mux.Handle("GET /api/compare", s.guard(s.compare))
	s.mux.Handle("GET /api/budget", s.guard(s.budget))
	s.mux.Handle("POST /api/budget/check", s.guard(s.checkBudget))
	s.mux.Handle("GET /api/checks", s.guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, waterfall.Checks)
	}))
	s.mux.Handle("GET /api/stream", s.guard(s.stream))
	s.mux.Handle("GET /", uiHandler())
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	start := time.Now()
	s.mux.ServeHTTP(w, r)
	if r.URL.Path != "/api/stream" {
		s.opt.Log.Debug("http", "method", r.Method, "path", r.URL.Path, "took", time.Since(start))
	}
}

func (s *Server) guard(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.opt.Token != "" {
			got := r.URL.Query().Get("token")
			if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
				got = v
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.opt.Token)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="harlow"`)
				writeError(w, http.StatusUnauthorized, "missing or wrong token")
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	})
}

func (s *Server) recording(w http.ResponseWriter, id string) *store.Recording {
	c := s.opt.Set.Get(id)
	if c == nil {
		writeError(w, http.StatusNotFound, "no such recording")
	}
	return c
}

// View is everything the panel shows of a recording but single requests.
type View struct {
	*store.Recording
	Files []waterfall.File `json:"files"`
}

func (s *Server) view(w http.ResponseWriter, r *http.Request) {
	if c := s.recording(w, r.PathValue("id")); c != nil {
		writeJSON(w, http.StatusOK, View{c, c.Files()})
	}
}

func (s *Server) request(w http.ResponseWriter, r *http.Request) {
	c := s.recording(w, r.PathValue("id"))
	if c == nil {
		return
	}
	d, ok := c.Request(r.URL.Query().Get("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "no such request in this recording")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// compare sets page a of one recording beside page b of another; without
// b it picks the page with the same address.
func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before := s.recording(w, q.Get("before"))
	if before == nil {
		return
	}
	after := s.recording(w, q.Get("after"))
	if after == nil {
		return
	}
	p, ok := before.PageFor(q.Get("a"))
	b := q.Get("b")
	if ok && b == "" {
		b = after.Match(p)
	}
	c, found := waterfall.Compare(before.Result, p.ID, after.Result, b)
	if !ok || !found {
		writeError(w, http.StatusNotFound, "no such page in this recording")
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) draft(w http.ResponseWriter, r *http.Request) {
	if c := s.recording(w, r.PathValue("id")); c != nil {
		writeJSON(w, http.StatusOK, map[string]string{"text": c.Draft(c.Info.Name)})
	}
}

// BudgetView is the budget in force, structured and as text.
type BudgetView struct {
	Budget *budget.Budget `json:"budget"`
	Text   string         `json:"text"`
}

func (s *Server) budget(w http.ResponseWriter, _ *http.Request) {
	b := s.opt.Set.Budget()
	v := BudgetView{Budget: b}
	if b != nil {
		var out strings.Builder
		_ = budget.Format(&out, b, "")
		v.Text = out.String()
	}
	writeJSON(w, http.StatusOK, v)
}

// BudgetCheck is the result of reading a budget text.
type BudgetCheck struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func (s *Server) checkBudget(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "a budget is at most 64 KiB")
		return
	}
	if _, err := budget.Load(bytes.NewReader(b), "budget"); err != nil {
		writeJSON(w, http.StatusOK, BudgetCheck{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, BudgetCheck{OK: true})
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	c := s.recording(w, r.PathValue("id"))
	if c == nil {
		return
	}
	format := r.URL.Query().Get("format")
	ext, ctype := "md", "text/markdown; charset=utf-8"
	switch format {
	case report.JSON:
		ext, ctype = "json", "application/json"
	case report.Table:
		ext, ctype = "txt", "text/plain; charset=utf-8"
	case report.Markdown, "":
		format = report.Markdown
	default:
		writeError(w, http.StatusBadRequest, "format: want markdown, json or table")
		return
	}
	var buf bytes.Buffer
	name := ""
	if b := s.opt.Set.Budget(); b != nil {
		name = b.Source
	}
	if err := report.Audit(&buf, c, name, report.Options{Format: format}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	file := strings.TrimSuffix(safeName(c.Info.Name), path.Ext(c.Info.Name))
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="harlow-%s.%s"`, file, ext))
	_, _ = w.Write(buf.Bytes())
}

// safeName keeps a file name to letters, digits, dot, dash and underscore.
func safeName(s string) string {
	s = path.Base(strings.ReplaceAll(s, `\`, "/"))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 || s == "." || s == "/" {
		return "recording"
	}
	out := b.String()
	if len(out) > 80 {
		out = out[:80]
	}
	return out
}

// upload reads a HAR file posted as the request body.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	if s.opt.MaxUpload <= 0 {
		writeError(w, http.StatusForbidden, "uploads are turned off")
		return
	}
	if s.opt.Set.Full() {
		writeError(w, http.StatusInsufficientStorage, "no room for more recordings; restart harlow to clear them")
		return
	}
	name := safeName(r.URL.Query().Get("name"))
	c, err := s.opt.Set.Add(http.MaxBytesReader(w, r.Body, s.opt.MaxUpload), name, "upload")
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the file is larger than %d bytes", s.opt.MaxUpload))
		return
	case errors.Is(err, har.ErrFormat):
		writeError(w, http.StatusUnsupportedMediaType, "this is not a HAR file")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.opt.Log.Info("recording uploaded", "pages", c.Info.Pages, "requests", c.Info.Requests)
	writeJSON(w, http.StatusCreated, c.Info)
}

// stream sends the list of recordings whenever it changes, at most twice a
// second, plus a heartbeat comment.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	changes, cancel := s.opt.Set.Subscribe()
	defer cancel()
	if err := sse(w, "hello", s.opt.Set.Infos()); err != nil {
		return
	}
	fl.Flush()
	beat := time.NewTicker(s.opt.Heartbeat)
	defer beat.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	dirty := false
	for {
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": beat\n\n"); err != nil {
				return
			}
			fl.Flush()
		case <-changes:
			dirty = true
		case <-tick.C:
			if !dirty {
				continue
			}
			dirty = false
			if err := sse(w, "recordings", s.opt.Set.Infos()); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func sse(w http.ResponseWriter, event string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	return err
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
