package har

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Scrubbed counts what Scrub took out.
type Scrubbed struct {
	Cookies int // cookies and cookie headers
	Headers int // credential headers
	Params  int // query parameters and passwords in URLs
	Bodies  int // request and answer bodies
}

// Total is everything taken out.
func (s Scrubbed) Total() int { return s.Cookies + s.Headers + s.Params + s.Bodies }

// Scrub copies a HAR file without cookies, credentials, secrets in URLs
// and bodies, so that it can be shown to others. Everything else, sizes
// and vendor fields included, stays.
func Scrub(r io.Reader, w io.Writer) (Scrubbed, error) {
	var n Scrubbed
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return n, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if _, ok := doc["log"].(map[string]any); !ok {
		return n, ErrFormat
	}
	n.walk("", doc)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return n, enc.Encode(doc)
}

func (n *Scrubbed) walk(name string, v any) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			n.walk(name, x)
		}
	case map[string]any:
		n.object(name, v)
		for k, x := range v {
			if s, ok := x.(string); ok {
				if m, params := MaskURL(s); m != s && (len(params) > 0 || strings.Contains(m, "://"+hidden+"@")) {
					v[k] = m
					n.Params += max(1, len(params))
				}
				continue
			}
			n.walk(k, x)
		}
	}
}

// object clears the secret parts of one object, which is known by the
// field that holds it.
func (n *Scrubbed) object(name string, v map[string]any) {
	value, _ := v["value"].(string)
	field, _ := v["name"].(string)
	switch name {
	case "headers":
		k := strings.ToLower(field)
		if !secretHeader[k] || value == "" {
			return
		}
		v["value"] = hidden
		if strings.HasSuffix(k, "cookie") {
			n.Cookies++
		} else {
			n.Headers++
		}
	case "cookies":
		if value != "" {
			v["value"] = hidden
			n.Cookies++
		}
	case "queryString", "params":
		if value != "" && (name == "params" || SecretParam(field)) {
			v["value"] = hidden
			n.Params++
		}
	case "postData", "content":
		if t, _ := v["text"].(string); t != "" {
			delete(v, "text")
			delete(v, "encoding")
			n.Bodies++
		}
	case "_webSocketMessages":
		if d, _ := v["data"].(string); d != "" {
			v["data"] = ""
			n.Bodies++
		}
	}
}
