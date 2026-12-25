package waterfall

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
)

// room is how far above today's numbers a drafted limit is set.
const room = 1.1

// Draft writes a budget that the recording just meets: its hosts, and
// limits a little above its heaviest and slowest page.
func (res *Result) Draft(source string) string {
	b := &budget.Budget{FirstParty: []string{}, ThirdParty: []string{}}
	for _, h := range res.Hosts {
		if h.Third {
			b.ThirdParty = append(b.ThirdParty, h.Host)
		} else {
			b.FirstParty = append(b.FirstParty, h.Host)
		}
	}
	slices.Sort(b.FirstParty)
	slices.Sort(b.ThirdParty)
	kb := func(n int64) int64 { return int64(math.Ceil(float64(n)*room/10_000)) * 10_000 }
	tenth := func(ms float64) time.Duration {
		return time.Duration(math.Ceil(max(0, ms)*room/100)) * 100 * time.Millisecond
	}
	for _, p := range res.Pages {
		b.MaxLoad = max(b.MaxLoad, tenth(p.Load))
		b.MaxFirstByte = max(b.MaxFirstByte, tenth(p.FirstByte))
		b.MaxRequests = max(b.MaxRequests, int(math.Ceil(float64(p.Requests)*room)))
		b.MaxWeight = max(b.MaxWeight, kb(p.Weight))
		for _, s := range p.Kinds {
			switch s.Kind {
			case Script:
				b.MaxScript = max(b.MaxScript, kb(s.Weight))
			case Image:
				b.MaxImage = max(b.MaxImage, kb(s.Weight))
			}
		}
	}
	var out strings.Builder
	_ = budget.Format(&out, b, "Drafted from "+source+", with a tenth of room above its slowest and heaviest page.\nCheck that every first-party host is yours, then tighten the limits.")
	return out.String()
}
