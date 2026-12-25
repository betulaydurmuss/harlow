package cache

import (
	"net/textproto"
	"testing"
	"time"
)

func policy(lines ...string) Policy {
	h := map[string]string{}
	for i := 0; i < len(lines); i += 2 {
		h[textproto.CanonicalMIMEHeaderKey(lines[i])] = lines[i+1]
	}
	return Read(func(n string) string { return h[textproto.CanonicalMIMEHeaderKey(n)] })
}

const (
	noon = "Mon, 14 Dec 2026 12:00:00 GMT"
	one  = "Mon, 14 Dec 2026 13:00:00 GMT"
	old  = "Fri, 04 Dec 2026 12:00:00 GMT"
)

func TestLifetime(t *testing.T) {
	for _, c := range []struct {
		name     string
		p        Policy
		life     time.Duration
		explicit bool
		text     string
	}{
		{"nothing", policy(), 0, false, "not said"},
		{"max-age", policy("Cache-Control", "public, max-age=3600"), time.Hour, true, "kept 1h"},
		{"quoted, odd case", policy("Cache-Control", `Max-Age="60"`), time.Minute, true, "kept 1m"},
		{"max-age beats Expires", policy("Cache-Control", "max-age=5", "Expires", one, "Date", noon), 5 * time.Second, true, "kept 5s"},
		{"Expires", policy("Expires", one, "Date", noon), time.Hour, true, "kept 1h"},
		{"Expires 0", policy("Expires", "0", "Date", noon), 0, true, "stale at once"},
		{"Expires past", policy("Expires", noon, "Date", one), 0, true, "stale at once"},
		{"guess", policy("Last-Modified", old, "Date", noon), 24 * time.Hour, false, "not said, guessed 1d"},
		{"no-store", policy("Cache-Control", "no-store, max-age=60"), 0, true, "never kept"},
		{"no-cache", policy("Cache-Control", "no-cache"), 0, true, "asked again each time"},
		{"pragma", policy("Pragma", "no-cache"), 0, true, "asked again each time"},
		{"vary all", policy("Cache-Control", "max-age=60", "Vary", "*"), 0, true, "asked again each time"},
		{"negative", policy("Cache-Control", "max-age=-1"), 0, true, "stale at once"},
		{"not a number", policy("Cache-Control", "max-age=soon"), 0, false, "not said"},
		{"huge", policy("Cache-Control", "max-age=9999999999999"), maxLifetime, true, "kept 10y"},
	} {
		if c.p.Lifetime != c.life || c.p.Explicit != c.explicit || c.p.String() != c.text {
			t.Errorf("%s: have %v %v %q", c.name, c.p.Lifetime, c.p.Explicit, c.p)
		}
	}
}

func TestShared(t *testing.T) {
	for _, c := range []struct {
		control string
		want    time.Duration
	}{
		{"max-age=60", time.Minute}, {"max-age=60, private", 0}, {"private, s-maxage=60", 0}, {"max-age=0, s-maxage=60", time.Minute}, {"no-store", 0}, {"s-maxage=0, max-age=60", 0},
	} {
		if got := policy("Cache-Control", c.control).Shared; got != c.want {
			t.Errorf("%s: have %v, want %v", c.control, got, c.want)
		}
	}
}

func TestAgeAndValidator(t *testing.T) {
	p := policy("Cache-Control", "max-age=60", "Age", "50", "ETag", `"a"`)
	if p.Left() != 10*time.Second || !p.Validator {
		t.Errorf("%+v", p)
	}
	if p := policy("Cache-Control", "max-age=60", "Age", "500"); p.Left() != 0 || p.Validator {
		t.Errorf("%+v", p)
	}
}
