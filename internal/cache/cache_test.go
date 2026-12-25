package cache

import (
	"net/textproto"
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
