// Package store holds the recordings a server or command works on. A
// recording is read and worked out once and does not change; a Set tells
// listeners when one is added.
package store

import (
	"io"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/har"
	"github.com/betulaydurmuss/harlow/internal/waterfall"
)

// Info describes a recording.
type Info struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Source   string    `json:"source"`
	Creator  string    `json:"creator"`
	Browser  string    `json:"browser"`
	Loaded   time.Time `json:"loaded"`
	Pages    int       `json:"pages"`
	Requests int       `json:"requests"`
}

// Recording is one HAR file, worked out.
type Recording struct {
	Info Info `json:"info"`
	*waterfall.Result
}

// Read reads one HAR file and checks it against a budget, which may be
// nil.
func Read(r io.Reader, name, source string, b *budget.Budget) (*Recording, error) {
	a, err := har.Read(r)
	if err != nil {
		return nil, err
	}
	res := waterfall.Analyze(a, b)
	return &Recording{Result: res, Info: Info{
		ID: "1", Name: name, Source: source, Creator: a.Creator, Browser: a.Browser, Loaded: time.Now().UTC(),
		Pages: res.Summary.Pages, Requests: res.Summary.Requests,
	}}, nil
}

// MaxRecordings is the most recordings a set takes.
const MaxRecordings = 100

// Set is the recordings a server knows about. It is safe for concurrent
// use.
type Set struct {
	budget *budget.Budget
	mu     sync.Mutex
	list   []*Recording
	subs   map[chan struct{}]struct{}
}

// NewSet returns an empty set checked against b, which may be nil.
func NewSet(b *budget.Budget) *Set {
	return &Set{budget: b, subs: map[chan struct{}]struct{}{}}
}

// Budget returns the budget recordings are checked against, or nil.
func (s *Set) Budget() *budget.Budget { return s.budget }

// Full reports whether the set takes no more recordings.
func (s *Set) Full() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.list) >= MaxRecordings
}

// Add reads a recording into the set. A file that cannot be read leaves
// nothing behind.
func (s *Set) Add(r io.Reader, name, source string) (*Recording, error) {
	rec, err := Read(r, name, source, s.budget)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec.Info.ID = strconv.Itoa(len(s.list) + 1)
	s.list = append(s.list, rec)
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	return rec, nil
}

// Get returns the recording with the given id, or nil.
func (s *Set) Get(id string) *Recording {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(r *Recording) bool { return r.Info.ID == id })
	if i < 0 {
		return nil
	}
	return s.list[i]
}

// Infos describes every recording, oldest first.
func (s *Set) Infos() []Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Info, 0, len(s.list))
	for _, r := range s.list {
		out = append(out, r.Info)
	}
	return out
}

// Subscribe returns a channel that receives a value, coalesced, whenever
// a recording is added, and a function to stop.
func (s *Set) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs[ch] = struct{}{}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subs, ch)
	}
}
