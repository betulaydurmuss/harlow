package har

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestScrub(t *testing.T) {
	in := `{"log":{"version":"1.2","_extra":12345678901234567890,"entries":[{
	"request":{"url":"https://a.example/x?token=hush1&p=2","headers":[{"name":"Cookie","value":"hush2"},{"name":"authorization","value":"hush3"},{"name":"Accept","value":"*/*"}],
	 "cookies":[{"name":"sid","value":"hush4"}],"queryString":[{"name":"token","value":"hush5"},{"name":"p","value":"2"}],
	 "postData":{"mimeType":"x","text":"hush6","params":[{"name":"card","value":"hush7"}]}},
	"response":{"headers":[{"name":"Set-Cookie","value":"hush8"}],"cookies":[],"content":{"size":9,"text":"hush9","encoding":"base64"}},
	"_webSocketMessages":[{"type":"send","data":"hush10"}],"_initiator":{"url":"https://u:hush11@a.example/"}}]}}`
	var out strings.Builder
	n, err := Scrub(strings.NewReader(in), &out)
	if err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Contains(s, "hush") {
		t.Errorf("left a secret: %s", s)
	}
	for _, want := range []string{"12345678901234567890", `"Accept"`, "*/*", "p=2", `"size":9`} {
		if !strings.Contains(s, want) {
			t.Errorf("lost %s", want)
		}
	}
	if (n != Scrubbed{Cookies: 3, Headers: 1, Params: 4, Bodies: 3}) || n.Total() != 11 {
		t.Errorf("counted %+v", n)
	}
	if !json.Valid([]byte(s)) {
		t.Error("not JSON")
	}
	if _, err := Read(strings.NewReader(s)); err != nil {
		t.Errorf("cannot read it back: %v", err)
	}
}

func TestScrubRefuses(t *testing.T) {
	for _, s := range []string{"", "{}", `{"log":1}`, "[1]"} {
		var out strings.Builder
		if _, err := Scrub(strings.NewReader(s), &out); !errors.Is(err, ErrFormat) || out.Len() > 0 {
			t.Errorf("%q: %v, wrote %q", s, err, out.String())
		}
	}
}
