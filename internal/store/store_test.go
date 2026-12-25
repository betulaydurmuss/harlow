package store

import (
	"strings"
	"testing"
)

const tiny = `{"log":{"entries":[{"request":{"method":"GET","url":"https://a.example/"},"response":{"status":200}}]}}`

func TestSet(t *testing.T) {
	s := NewSet(nil)
	ch, stop := s.Subscribe()
	r, err := s.Add(strings.NewReader(tiny), "a.har", "x")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	default:
		t.Error("no word of the new recording")
	}
	if r.Info.ID != "1" || r.Info.Requests != 1 || s.Get("1") != r || s.Get("2") != nil || s.Budget() != nil {
		t.Errorf("%+v", r.Info)
	}
	stop()
	if _, err := s.Add(strings.NewReader("no"), "b", "x"); err == nil || len(s.Infos()) != 1 {
		t.Error("a broken file was taken")
	}
	select {
	case <-ch:
		t.Error("told after stop")
	default:
	}
}

func TestFull(t *testing.T) {
	s := NewSet(nil)
	for range MaxRecordings {
		if s.Full() {
			t.Fatal("full too early")
		}
		if _, err := s.Add(strings.NewReader(tiny), "a", "x"); err != nil {
			t.Fatal(err)
		}
	}
	if !s.Full() {
		t.Error("not full")
	}
}
