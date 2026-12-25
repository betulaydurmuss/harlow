// Package cache reads what an answer's headers say about keeping it: for
// how long, by whom, and how to ask whether it changed. It follows RFC
// 9111.
package cache

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Policy is what the headers allow.
type Policy struct {
	NoStore   bool
	NoCache   bool
	Private   bool
	Public    bool
	Immutable bool
	// Lifetime is how long a browser may use the answer without asking.
	Lifetime time.Duration
	// Explicit says the server set the lifetime; otherwise it is the guess
	// browsers make from Last-Modified, or zero.
	Explicit bool
	// Shared is how long a proxy or CDN may, zero if it must not.
	Shared time.Duration
	// Age is how old the answer was when it arrived.
	Age time.Duration
	// Validator says the server can be asked whether the answer changed.
	Validator bool
	VaryAll   bool
}

// maxLifetime is the longest lifetime told apart, ten years.
const maxLifetime = 10 * 365 * 24 * time.Hour

func seconds(s string) (time.Duration, bool) {
	n, err := strconv.ParseInt(strings.Trim(strings.TrimSpace(s), `"`), 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(min(max(n, 0), int64(maxLifetime/time.Second))) * time.Second, true
}

// Read works out the policy from the headers get returns.
func Read(get func(name string) string) Policy {
	var p Policy
	maxAge, hasMax := time.Duration(0), false
	shared, hasShared := time.Duration(0), false
	for d := range strings.SplitSeq(get("Cache-Control"), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(d), "=")
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "no-store":
			p.NoStore = true
		case "no-cache":
			p.NoCache = true
		case "private":
			p.Private = true
		case "public":
			p.Public = true
		case "immutable":
			p.Immutable = true
		case "max-age":
			if n, ok := seconds(v); ok && !hasMax {
				maxAge, hasMax = n, true
			}
		case "s-maxage":
			if n, ok := seconds(v); ok && !hasShared {
				shared, hasShared = n, true
			}
		}
	}
	if get("Cache-Control") == "" && strings.EqualFold(strings.TrimSpace(get("Pragma")), "no-cache") {
		p.NoCache = true
	}
	date, dateErr := http.ParseTime(get("Date"))
	modified, modErr := http.ParseTime(get("Last-Modified"))
	p.Validator = get("ETag") != "" || modErr == nil
	p.VaryAll = strings.TrimSpace(get("Vary")) == "*"
	p.Age, _ = seconds(get("Age"))
	switch exp := get("Expires"); {
	case hasMax:
		p.Lifetime, p.Explicit = maxAge, true
	case exp != "":
		// An Expires that is not a date, such as 0, means already stale.
		p.Explicit = true
		if t, err := http.ParseTime(exp); err == nil && dateErr == nil {
			p.Lifetime = min(max(0, t.Sub(date)), maxLifetime)
		}
	case modErr == nil && dateErr == nil && date.After(modified):
		p.Lifetime = min(date.Sub(modified)/10, 7*24*time.Hour)
	}
	if p.NoStore || p.NoCache || p.VaryAll {
		p.Lifetime = 0
		p.Explicit = true
	}
	switch {
	case p.NoStore || p.Private || p.NoCache:
	case hasShared:
		p.Shared = shared
	case p.Public || p.Explicit:
		p.Shared = p.Lifetime
	}
	return p
}

// Left is how long the answer was still fresh when it arrived.
func (p Policy) Left() time.Duration { return max(0, p.Lifetime-p.Age) }

// String says the policy in a few words.
func (p Policy) String() string {
	switch {
	case p.NoStore:
		return "never kept"
	case p.NoCache || p.VaryAll:
		return "asked again each time"
	case p.Explicit && p.Lifetime == 0:
		return "stale at once"
	case p.Explicit:
		return "kept " + Span(p.Lifetime)
	case p.Lifetime > 0:
		return "not said, guessed " + Span(p.Lifetime)
	}
	return "not said"
}

// Span writes a lifetime with its largest unit.
func Span(d time.Duration) string {
	const day = 24 * time.Hour
	for _, u := range []struct {
		d time.Duration
		s string
	}{{365 * day, "y"}, {day, "d"}, {time.Hour, "h"}, {time.Minute, "m"}} {
		if d >= u.d {
			return strconv.FormatInt(int64(d/u.d), 10) + u.s
		}
	}
	return strconv.FormatInt(int64(d/time.Second), 10) + "s"
}
