package demo

import (
	"fmt"
	"io"
	"time"
)

// Budget is what the shop expects of its pages.
const Budget = `# What the shop expects of its pages.
first-party shop.example *.shop.example
third-party fonts.typehouse.example tags.metrics.example

max-load 3s
max-first-byte 900ms
max-requests 45
max-weight 1.5MB
max-script 400KB

# single requests
max-wait 500ms
max-blocking 400ms
heavy-image 250KB
min-cache 30d
`

const (
	www    = "https://www.shop.example"
	static = "https://static.shop.example"
	photos = "https://photos.shop.example"
	api    = "https://api.shop.example"
	fonts  = "https://fonts.typehouse.example"
	tags   = "https://tags.metrics.example"
	chat   = "https://widget.helpchat.example"
	crowd  = "https://pixel.crowdreach.example"

	year = "public, max-age=31536000, immutable"
)

// Files of each kind, with what they have in common.

func page(url string, size int, wait float64) file {
	return file{url: url, size: size, wait: wait, packed: true, prio: "VeryHigh", kind: "document", mime: "text/html; charset=utf-8", keep: "private, no-cache", etag: true}
}

func style(url, by string, size int) file {
	return file{url: url, by: by, size: size, wait: 12, after: 3, prio: "VeryHigh", kind: "stylesheet", mime: "text/css", etag: true}
}

func script(url, by string, size int) file {
	return file{url: url, by: by, size: size, wait: 14, after: 4, prio: "High", kind: "script", mime: "application/javascript", etag: true}
}

func image(url, by string, size int) file {
	mime := "image/jpeg"
	if url[len(url)-5:] == ".webp" {
		mime = "image/webp"
	}
	return file{url: url, by: by, size: size, wait: 16, after: 9, prio: "Low", kind: "image", mime: mime, etag: true}
}

func font(url, by string, size int) file {
	return file{url: url, by: by, size: size, wait: 10, after: 6, prio: "High", kind: "font", mime: "font/woff2", keep: year, etag: true}
}

func data(url, by string, size int, wait float64) file {
	return file{url: url, by: by, size: size, wait: wait, after: 8, packed: true, prio: "High", kind: "fetch", mime: "application/json", keep: "no-store"}
}

// with changes a file and returns it.
func (f file) with(change func(*file)) file {
	change(&f)
	return f
}

func keep(v string) func(*file) { return func(f *file) { f.keep = v } }
func packed(f *file)            { f.packed = true }
func deferred(f *file)          { f.prio = "Low" }
func late(f *file)              { f.late, f.prio = true, "Low" }

var day = time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)

// shared are the files every page of the old shop loads.
func shared(doc string) []file {
	app := static + "/js/app.js"
	heavy := func(f *file) { f.cookie = 1400 }
	out := []file{
		style(static+"/css/base.css", doc, 148_000).with(heavy),
		style(static+"/css/theme.css", static+"/css/base.css", 61_000).with(heavy),
		style(static+"/css/icons.css", static+"/css/theme.css", 34_000).with(heavy),
		script(static+"/js/vendor.js", doc, 412_000).with(heavy),
		script(app, doc, 236_000).with(heavy).with(keep("max-age=3600")),
		script(static+"/js/carousel.js", doc, 58_000).with(heavy),
		font(static+"/fonts/text.woff2", static+"/css/icons.css", 41_000).with(func(f *file) { f.again = true }),
		font(fonts+"/display.woff2", static+"/css/theme.css", 38_000),
		image(static+"/img/logo.png", doc, 18_000).with(func(f *file) { f.mime, f.cookie, f.keep = "image/png", 1400, "max-age=600" }),
		data(api+"/v1/session?api_key=demo-key-not-real", app, 900, 160).with(func(f *file) { f.sent = []string{"Authorization: Bearer demo"} }),
		data(api+"/v1/menu", api+"/v1/session?api_key=demo-key-not-real", 14_000, 640),
		script(tags+"/t.js", doc, 92_000).with(packed).with(deferred).with(keep("max-age=7200")),
		script(chat+"/loader.js", tags+"/t.js", 21_000).with(packed).with(late).with(keep("no-cache")),
		script(chat+"/widget.js", chat+"/loader.js", 318_000).with(packed).with(late).with(keep("max-age=300")),
		data(chat+"/v2/presence", chat+"/widget.js", 700, 210).with(late),
		{url: crowd + "/p.gif", by: tags + "/t.js", size: 43, wait: 30, prio: "Low", kind: "ping", mime: "image/gif", keep: "no-store", late: true, bare: true},
	}
	return out
}

// before is the shop as it was.
func before() site {
	home, list, item := www+"/", www+"/c/boots", www+"/p/trail-boot-41"
	photo := func(doc, name string, n, size int) []file {
		var out []file
		for i := range n {
			out = append(out, image(fmt.Sprintf("%s/%s-%d.jpg", photos, name, i+1), doc, size+i*7000))
		}
		return out
	}
	hop := func(from, to, by string) file {
		return file{url: from, by: by, redirect: to, status: 301, wait: 35, kind: "document", mime: "text/html", prio: "VeryHigh", after: 1}
	}
	first := []file{hop("http://shop.example/", "https://shop.example/", ""), hop("https://shop.example/", home, "http://shop.example/")}
	first = append(first, page(home, 86_000, 720).with(func(f *file) {
		f.by, f.after = "https://shop.example/", 1
		f.keep = "public, max-age=300"
		f.headers = []string{"Set-Cookie: session=demo; Path=/; HttpOnly"}
	}))
	first = append(first, shared(home)...)
	first = append(first, image(photos+"/hero-winter.jpg", home, 940_000),
		image(static+"/img/banner-2019.jpg", home, 600).with(func(f *file) { f.status, f.mime = 404, "text/html" }),
		data(api+"/v1/recommended", static+"/js/carousel.js", 300, 890).with(func(f *file) { f.status = 500 }))
	first = append(first, photo(home, "teaser", 8, 64_000)...)

	second := append([]file{page(list, 128_000, 540)}, shared(list)...)
	second = append(second, photo(list, "boot", 18, 48_000)...)
	second = append(second, data(api+"/v1/stock?list=boots", static+"/js/app.js", 22_000, 380))

	third := append([]file{page(item, 94_000, 610)}, shared(item)...)
	third = append(third, photo(item, "trail-boot-41", 6, 210_000)...)
	third = append(third, script(static+"/js/zoom.js", item, 74_000), script(static+"/js/zoom.js", static+"/js/app.js", 74_000).with(deferred).with(func(f *file) { f.again = true }),
		image("http://photos.shop.example/size-chart.jpg", item, 88_000),
		data(api+"/v1/reviews?item=41", static+"/js/app.js", 31_000, 920))
	return site{
		start: day,
		hosts: map[string]host{
			"shop.example": {"192.0.2.10", "http/1.1", 38, false}, "www.shop.example": {"192.0.2.10", "h2", 38, false},
			"static.shop.example": {"192.0.2.20", "http/1.1", 36, false}, "photos.shop.example": {"192.0.2.30", "http/1.1", 41, true},
			"api.shop.example": {"192.0.2.40", "h2", 44, false}, "fonts.typehouse.example": {"198.51.100.7", "h2", 22, false},
			"tags.metrics.example": {"198.51.100.21", "h2", 25, false}, "widget.helpchat.example": {"203.0.113.5", "h2", 96, false},
			"pixel.crowdreach.example": {"203.0.113.9", "h2", 60, false},
		},
		visits: []visit{{"Home", first}, {"Boots", second}, {"Trail boot", third}},
	}
}

// after is the shop once it was tidied up: bundled and compressed files
// with hashes in their names, HTTP/2 everywhere, smaller images.
func after() site {
	home, list, item := www+"/", www+"/c/boots", www+"/p/trail-boot-41"
	common := func(doc string) []file {
		app := static + "/js/app.4f1c9e27.js"
		return []file{
			style(static+"/css/shop.b81d03ea.css", doc, 118_000).with(packed).with(keep(year)),
			script(app, doc, 341_000).with(packed).with(deferred).with(keep(year)),
			font(static+"/fonts/text.woff2", doc, 41_000), font(fonts+"/display.woff2", doc, 38_000),
			image(static+"/img/logo.9ac4417d.webp", doc, 6_000).with(keep(year)),
			data(api+"/v1/session", app, 900, 90).with(func(f *file) { f.sent = []string{"Authorization: Bearer demo"} }),
			data(api+"/v1/menu", doc, 14_000, 70),
			script(tags+"/t.js", doc, 92_000).with(packed).with(late).with(keep("max-age=7200")),
		}
	}
	photo := func(doc, name string, n, size int) []file {
		var out []file
		for i := range n {
			out = append(out, image(fmt.Sprintf("%s/%s-%d.webp", photos, name, i+1), doc, size+i*2000).with(keep("public, max-age=7776000")))
		}
		return out
	}
	first := append([]file{page(home, 71_000, 130)}, common(home)...)
	first = append(first, image(photos+"/hero-winter.webp", home, 148_000).with(keep("public, max-age=7776000")), data(api+"/v1/recommended", static+"/js/app.4f1c9e27.js", 9_000, 110))
	first = append(first, photo(home, "teaser", 8, 21_000)...)
	second := append([]file{page(list, 104_000, 150)}, common(list)...)
	second = append(second, photo(list, "boot", 18, 16_000)...)
	second = append(second, data(api+"/v1/stock?list=boots", static+"/js/app.4f1c9e27.js", 22_000, 120))
	third := append([]file{page(item, 79_000, 140)}, common(item)...)
	third = append(third, photo(item, "trail-boot-41", 6, 52_000)...)
	third = append(third, script(static+"/js/zoom.03bd77f1.js", item, 74_000).with(packed).with(deferred).with(keep("max-age=86400")),
		data(api+"/v1/reviews?item=41", static+"/js/app.4f1c9e27.js", 31_000, 640))
	return site{
		start: day.AddDate(0, 0, 3),
		hosts: map[string]host{
			"www.shop.example": {"192.0.2.10", "h2", 38, false}, "static.shop.example": {"192.0.2.20", "h2", 24, false},
			"photos.shop.example": {"192.0.2.20", "h2", 24, false}, "api.shop.example": {"192.0.2.40", "h2", 44, false},
			"fonts.typehouse.example": {"198.51.100.7", "h2", 22, false}, "tags.metrics.example": {"198.51.100.21", "h2", 25, false},
		},
		visits: []visit{{"Home", first}, {"Boots", second}, {"Trail boot", third}},
	}
}

// WriteBefore writes the recording of the shop as it was.
func WriteBefore(w io.Writer) error { return before().write(w) }

// WriteAfter writes the recording made three days later.
func WriteAfter(w io.Writer) error { return after().write(w) }
