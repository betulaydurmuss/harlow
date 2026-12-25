package har

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// hidden stands in for a masked value.
const hidden = "hidden"

// secretName matches query parameters that carry credentials. Names are
// compared as whole words, so "tokenizer" is not one.
var secretName = regexp.MustCompile(`(?i)(^|[_.\-])(access_?token|id_?token|refresh_?token|auth_?token|token|jwt|api_?key|secret|client_?secret|password|passwd|pwd|session_?id|sid|sig|signature|credential|x-amz-signature|x-amz-security-token)$`)

// SecretParam reports whether a query parameter by that name is likely
// to hold a secret.
func SecretParam(name string) bool { return secretName.MatchString(name) }

// secretHeader lists headers whose value is never kept.
var secretHeader = map[string]bool{
	"cookie": true, "set-cookie": true, "authorization": true, "proxy-authorization": true,
	"x-api-key": true, "x-auth-token": true, "x-csrf-token": true, "x-xsrf-token": true, "x-amz-security-token": true,
}

// urlHeader lists headers that hold a URL.
var urlHeader = map[string]bool{"referer": true, "location": true, "content-location": true, "origin": true, "sourcemap": true}

// MaskURL hides user names, passwords and the values of secret
// parameters in a URL, and returns the names of the parameters hidden.
// Text that is not a URL comes back as it is.
func MaskURL(s string) (masked string, params []string) {
	if len(s) >= 5 && strings.EqualFold(s[:5], "data:") {
		head, _, _ := strings.Cut(s, ",")
		if len(head) > 100 {
			head = "data:"
		}
		return head + ",...", nil
	}
	scheme, rest, ok := strings.Cut(s, "://")
	if !ok && !strings.Contains(s, "?") {
		return s, nil
	}
	if ok {
		host := len(rest)
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			host = i
		}
		if i := strings.LastIndexByte(rest[:host], '@'); i >= 0 {
			rest = hidden + rest[i:]
		}
		s = scheme + "://" + rest
	}
	s, frag, hasFrag := strings.Cut(s, "#")
	path, query, hasQuery := strings.Cut(s, "?")
	if hasQuery {
		query, params = maskQuery(query)
		s = path + "?" + query
	}
	if hasFrag {
		// Sign-in answers put tokens behind the #.
		if strings.Contains(frag, "=") {
			var more []string
			frag, more = maskQuery(frag)
			params = append(params, more...)
		}
		s += "#" + frag
	}
	return s, params
}

func maskQuery(q string) (string, []string) {
	var params []string
	parts := strings.Split(q, "&")
	for i, p := range parts {
		k, v, _ := strings.Cut(p, "=")
		name, err := url.QueryUnescape(k)
		if err != nil {
			name = k
		}
		if v != "" && SecretParam(name) {
			parts[i] = k + "=" + hidden
			params = append(params, clip(name))
		}
	}
	return strings.Join(parts, "&"), params
}

// maskHeaders copies headers without the values that are secret.
func maskHeaders(hs []Header) []Header {
	out := make([]Header, 0, min(len(hs), maxHeaders))
	for _, h := range hs[:min(len(hs), maxHeaders)] {
		name := strings.ToLower(h.Name)
		switch {
		case secretHeader[name]:
			h.Value = fmt.Sprintf("(%s, %d bytes)", hidden, len(h.Value))
		case urlHeader[name]:
			h.Value, _ = MaskURL(h.Value)
		}
		out = append(out, Header{clip(h.Name), clip(h.Value)})
	}
	return out
}

// clean replaces control and formatting characters with spaces.
func clean(s string) string {
	bad := func(r rune) bool { return r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }
	if strings.IndexFunc(s, bad) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if bad(r) {
			return ' '
		}
		return r
	}, s)
}
