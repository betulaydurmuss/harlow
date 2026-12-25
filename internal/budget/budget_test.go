package budget

import (
	"strings"
	"testing"
)

const example = `# the shop
first-party shop.example *.Shop.example.
third-party fonts.example
max-load 3s          # on a phone
max-weight 1.5MB
max-requests 60
max-image 300KB
min-cache 30d
max-depth 3
`

func load(t *testing.T, s string) *Budget {
	t.Helper()
	b, err := Load(strings.NewReader(s), "x.budget")
	if err != nil {
		t.Fatal(err)
	}
	return b
}
