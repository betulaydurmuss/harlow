package waterfall

// Levels of a finding, worst last.
const (
	Info = "info"
	Warn = "warn"
	Bad  = "bad"
)

// Rank orders levels; an unknown one is 0.
func Rank(level string) int {
	switch level {
	case Info:
		return 1
	case Warn:
		return 2
	case Bad:
		return 3
	}
	return 0
}

// Check describes one kind of finding.
type Check struct {
	Code  string `json:"code"`
	Level string `json:"level"`
	Title string `json:"title"`
	Why   string `json:"why"`
	Fix   string `json:"fix"`
	// Budget says the check needs a budget.
	Budget bool `json:"budget"`
}

// Checks is every finding harlow can raise, worst first.
var Checks = []Check{
	{"server-error", Bad, "Server error",
		"The server answered with a 5xx status: it failed, or something behind it did. The page went on without the file, or not at all.",
		"Look for the request in the server's log at the time given.", false},
	{"mixed-content", Bad, "Plain HTTP on a secure page",
		"The page came over HTTPS but asked for this file over HTTP, where anyone on the way can read or change it. Browsers block such scripts and styles.",
		"Ask for the file over HTTPS.", false},
	{"secret-in-url", Bad, "Secret in a URL",
		"A query parameter looks like a password, key or token. URLs end up in server logs, browser history and Referer headers.",
		"Send it in a header or in the body, and replace the secret: it has been written down in places you do not control.", false},
	{"shared-private", Bad, "Personal answer a shared cache may keep",
		"The answer sets a cookie, or was given to a signed-in user, and its headers let a proxy or CDN hand it to others.",
		"Send Cache-Control: private, or no-store when it must not be kept at all.", false},
	{"over-budget", Bad, "Over the budget",
		"The page is above a limit the site set for itself.",
		"See what grew with harlow compare, or raise the limit on purpose.", true},
	{"failed-request", Warn, "Request without a usable answer",
		"The answer was a 4xx status, or there was none: a file that moved, an expired link, or a request an extension or policy blocked.",
		"Remove the reference or put the file back. Each one costs a full round trip.", false},
	{"slow-server", Warn, "Slow answer",
		"The server took longer to start answering than the budget allows. The time covers the server's work and one trip there and back.",
		"Cache the answer near the visitor, or look at what the server waits for.", false},
	{"queued", Warn, "Requests waiting for a connection",
		"The browser held requests back before sending them. Over HTTP/1.1 it opens at most six connections to a host, and the rest wait in line.",
		"Serve the host over HTTP/2 or HTTP/3, or ask for fewer files at once.", false},
	{"render-blocking", Warn, "Files that hold up the first paint",
		"The browser shows nothing until the style sheets and plain scripts in the head have arrived.",
		"Add defer to scripts, inline the few styles the top of the page needs and load the rest later.", false},
	{"deep-chain", Warn, "Files that load one after another",
		"Each file in the chain is only found once the one before it has arrived, so the browser cannot fetch them side by side.",
		"Name the last files in the page with a preload link, or bundle the chain.", false},
	{"redirects", Warn, "Time lost to redirects",
		"The browser was sent elsewhere before it got an answer. Each stop costs at least one round trip, often with a new connection.",
		"Link to the final address. Join several redirects into one.", false},
	{"no-lifetime", Warn, "Static file without a lifetime",
		"No header says how long the file may be kept, so each browser guesses. Some ask again on every page, some show an old copy.",
		"Send Cache-Control: max-age=31536000, immutable for files with a hash in their name, and a shorter max-age for others.", false},
	{"short-lifetime", Warn, "Static file kept too briefly",
		"The file may be kept for less time than the budget asks for, so returning visitors download or ask for it again.",
		"Put a hash in the file's name and let it be kept for a year.", false},
	{"refetched", Warn, "Downloaded again while still fresh",
		"The browser had a copy it was allowed to use, and downloaded the file again all the same. A disabled cache in the developer tools looks like this too.",
		"Record again with the cache on. If it stays, look for a Vary header that changes, or for reloads forced by script.", false},
	{"duplicate-request", Warn, "Same file fetched twice on one page",
		"The page downloaded the same address more than once, often because a preload does not match the later request.",
		"Compare the two requests: crossorigin, as and credentials must agree.", false},
	{"uncompressed", Warn, "Text sent uncompressed",
		"Text shrinks to about a third with gzip or Brotli. This file crossed the network at full size.",
		"Turn compression on for this content type.", false},
	{"heavy-image", Warn, "Heavy image",
		"The image is larger than the budget allows for one image.",
		"Resize it to the size it is shown at and use WebP or AVIF.", false},
	{"unlisted-host", Warn, "Outside host the budget does not name",
		"The page loads from a host that is neither the site's own nor on its list. New tags often bring in others.",
		"Find out what added it. If it belongs, list it with a third-party line.", true},
	{"reconnects", Warn, "Connections opened over and over",
		"The page opened more connections to this host than its protocol needs. Each one costs a lookup and two or three round trips.",
		"Keep connections alive on the server, and use the same credentials mode for requests to one host.", false},
	{"old-protocol", Info, "Host that speaks only HTTP/1",
		"All requests to this host used HTTP/1, which carries one request at a time on a connection.",
		"Turn on HTTP/2; most servers need one line for it.", false},
	{"no-validator", Info, "File that cannot be checked for changes",
		"The answer has neither an ETag nor a Last-Modified date. Once its lifetime is over it is downloaded in full, changed or not.",
		"Let the server send an ETag.", false},
	{"cookie-weight", Info, "Cookies sent with static files",
		"Requests for static files carry more than a kilobyte of cookies each, upstream, where connections are slowest.",
		"Set cookies for the paths that need them, or serve static files from a host without cookies.", false},
	{"no-timing", Info, "Requests without timings",
		"The file does not say how long these requests spent in each phase, so slow answers among them go unseen.",
		"Record the page with the browser's developer tools.", false},
}

// CheckFor returns the check with the given code; one that is not known
// has no Why.
func CheckFor(code string) Check {
	for _, c := range Checks {
		if c.Code == code {
			return c
		}
	}
	return Check{Code: code, Level: Warn, Title: code}
}
