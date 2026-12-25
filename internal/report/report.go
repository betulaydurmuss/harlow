// Package report writes what the analysis found as a table for the
// terminal, as JSON, or as Markdown for a ticket.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/betulaydurmuss/harlow/internal/budget"
	"github.com/betulaydurmuss/harlow/internal/store"
	"github.com/betulaydurmuss/harlow/internal/waterfall"
)

// Formats.
const (
	Table    = "table"
	JSON     = "json"
	Markdown = "markdown"
)

func checkFormat(f string) error {
	switch f {
	case Table, JSON, Markdown:
		return nil
	}
	return fmt.Errorf("format %q is not table, json or markdown", f)
}

// Options filter the findings of an audit.
type Options struct {
	Format string
	// Level keeps findings at this level or worse.
	Level string
	// Code keeps one kind of finding.
	Code  string
	Limit int
}

// Check reports options that make no sense.
func (o Options) Check() error {
	if err := checkFormat(o.Format); err != nil {
		return err
	}
	if o.Level != "" && waterfall.Rank(o.Level) == 0 {
		return fmt.Errorf("level %q is not info, warn or bad", o.Level)
	}
	if o.Code != "" && waterfall.CheckFor(o.Code).Why == "" {
		return fmt.Errorf("no finding is called %q; see harlow checks", o.Code)
	}
	if o.Limit < 0 {
		return fmt.Errorf("limit %d is negative", o.Limit)
	}
	return nil
}

// Pick returns the findings the options keep.
func Pick(fs []waterfall.Finding, o Options) []waterfall.Finding {
	out := []waterfall.Finding{}
	for _, f := range fs {
		if waterfall.Rank(f.Level) < waterfall.Rank(o.Level) || o.Code != "" && f.Code != o.Code {
			continue
		}
		out = append(out, f)
		if o.Limit > 0 && len(out) == o.Limit {
			break
		}
	}
	return out
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

var mdSpecial = strings.NewReplacer(`\`, `\\`, "|", `\|`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", "&lt;", ">", "&gt;", "#", `\#`, "\n", " ")

// md escapes text that came from a recording for a Markdown document.
func md(s string) string { return mdSpecial.Replace(s) }

// table writes rows under a header, aligned for the terminal or as a
// Markdown table with its cells escaped.
func table(b *strings.Builder, markdown bool, head []string, rows [][]string) {
	if markdown {
		b.WriteString("| " + strings.Join(head, " | ") + " |\n|" + strings.Repeat("---|", len(head)) + "\n")
		for _, r := range rows {
			for _, c := range r {
				b.WriteString("| " + md(c) + " ")
			}
			b.WriteString("|\n")
		}
		return
	}
	tw := tabwriter.NewWriter(b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.ToUpper(strings.Join(head, "\t")))
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	_ = tw.Flush() // a strings.Builder takes everything
}

// list writes a slice as JSON or as a table.
func list(w io.Writer, format string, v any, head []string, rows [][]string) error {
	if err := checkFormat(format); err != nil {
		return err
	}
	if format == JSON {
		return writeJSON(w, v)
	}
	var b strings.Builder
	table(&b, format == Markdown, head, rows)
	_, err := io.WriteString(w, b.String())
	return err
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func number(n int) string {
	if n == 0 {
		return "-"
	}
	return strconv.Itoa(n)
}

func size(n int64) string {
	if n < 0 {
		return "-"
	}
	return budget.Size(n)
}

// saves says what fixing a finding is worth.
func saves(f waterfall.Finding) string {
	var out []string
	if f.Millis >= 1 {
		out = append(out, waterfall.Millis(f.Millis))
	}
	if f.Bytes > 0 {
		out = append(out, size(f.Bytes))
	}
	return orDash(strings.Join(out, ", "))
}

// clip shortens s to n characters.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-3]) + "..."
	}
	return s
}

// Verdict sums up a summary in a few words.
func Verdict(s waterfall.Summary) string {
	switch {
	case s.Bad > 0:
		return "something is broken, unsafe or over budget"
	case s.Warn > 0:
		return "could be faster"
	}
	return "clean"
}

func headline(r *store.Recording, budgetName string) string {
	b := "no budget"
	if budgetName != "" {
		b = "budget " + budgetName
	}
	return fmt.Sprintf("%s  %s, %s, %s: %s", r.Info.Name, plural(r.Summary.Pages, "page"), plural(r.Summary.Requests, "request"), b, Verdict(r.Summary))
}

func counts(r *store.Recording) []string {
	s := r.Summary
	lines := []string{fmt.Sprintf("%s over the network, %s unpacked, from %s; %s answered from the browser's cache",
		size(s.Weight), size(s.Size), plural(s.Hosts, "host"), plural(s.Cached, "request"))}
	if s.Third > 0 {
		lines = append(lines, fmt.Sprintf("%s and %s of it from outside hosts", plural(s.Third, "request"), size(s.ThirdWeight)))
	}
	if s.Dropped > 0 {
		lines = append(lines, fmt.Sprintf("%s over the limit were left out", plural(s.Dropped, "request")))
	}
	return append(lines, fmt.Sprintf("findings: %d bad, %d warn, %d info", s.Bad, s.Warn, s.Info))
}

var pageHead = []string{"page", "title", "first byte", "unblocked", "dom ready", "load", "requests", "weight", "a day later", "level"}

func pageRows(ps []waterfall.Page) [][]string {
	rows := make([][]string, 0, len(ps))
	for _, p := range ps {
		rows = append(rows, []string{
			p.ID, clip(p.Title, 50), waterfall.Millis(p.FirstByte), waterfall.Millis(p.Unblocked), waterfall.Millis(p.DOMReady), waterfall.Millis(p.Load),
			strconv.Itoa(p.Requests), size(p.Weight), size(p.AgainWeight), orDash(p.Level),
		})
	}
	return rows
}

// Pages lists page loads.
func Pages(w io.Writer, ps []waterfall.Page, format string) error {
	return list(w, format, ps, pageHead, pageRows(ps))
}

// Audit writes the summary and the findings of a recording.
func Audit(w io.Writer, r *store.Recording, budgetName string, o Options) error {
	if err := o.Check(); err != nil {
		return err
	}
	fs := Pick(r.Findings, o)
	if o.Format == JSON {
		return writeJSON(w, struct {
			Info     store.Info          `json:"info"`
			Summary  waterfall.Summary   `json:"summary"`
			Pages    []waterfall.Page    `json:"pages"`
			Findings []waterfall.Finding `json:"findings"`
		}{r.Info, r.Summary, r.Pages, fs})
	}
	var b strings.Builder
	if o.Format == Markdown {
		auditMarkdown(&b, r, budgetName, fs)
	} else {
		fmt.Fprintf(&b, "%s\n%s\n\n", headline(r, budgetName), strings.Join(counts(r), "\n"))
		if len(fs) == 0 {
			b.WriteString("No findings.\n")
		} else {
			rows := make([][]string, 0, len(fs))
			for _, f := range fs {
				rows = append(rows, []string{f.Level, f.Code, clip(subject(f), 60), number(f.Count), saves(f), clip(f.Detail, 110)})
			}
			table(&b, false, []string{"level", "finding", "subject", "requests", "saves", "detail"}, rows)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// subject names what a finding is about; a request or page by its id
// too, so that it can be looked up.
func subject(f waterfall.Finding) string {
	if f.Kind == waterfall.KindHost {
		return f.Subject
	}
	return f.Ref + " " + f.Subject
}

func auditMarkdown(b *strings.Builder, r *store.Recording, budgetName string, fs []waterfall.Finding) {
	fmt.Fprintf(b, "# Page load audit: %s\n\n%s\n", md(r.Info.Name), md(headline(r, budgetName)))
	for _, l := range counts(r) {
		b.WriteString("\n- " + md(l))
	}
	b.WriteString("\n")
	if len(r.Pages) > 0 {
		b.WriteString("\n## Pages\n\n")
		table(b, true, pageHead, pageRows(r.Pages))
	}
	b.WriteString("\n## Findings\n\n")
	if len(fs) == 0 {
		b.WriteString("None.\n")
	}
	for _, f := range fs {
		c := waterfall.CheckFor(f.Code)
		fmt.Fprintf(b, "### %s: %s\n\n**%s** %s: %s.\n\n%s\n\n*What to do:* %s\n\n",
			f.Level, f.Title, f.Code, md(subject(f)), md(f.Detail), c.Why, c.Fix)
	}
}

// Requests lists requests with a small waterfall.
func Requests(w io.Writer, r *store.Recording, page, format string) error {
	reqs := []waterfall.Request{}
	ends := map[string]float64{}
	for _, q := range r.Requests {
		if page != "" && q.Page != page {
			continue
		}
		reqs = append(reqs, q)
		ends[q.Page] = max(ends[q.Page], q.End())
	}
	rows := make([][]string, 0, len(reqs))
	for _, q := range reqs {
		rows = append(rows, []string{
			q.ID, bar(q, ends[q.Page]), waterfall.Millis(q.Start), waterfall.Millis(q.Time), answer(q), q.Kind, weight(q), clip(q.Host+" "+q.Name, 60), orDash(q.Level),
		})
	}
	return list(w, format, reqs, []string{"request", "waterfall", "start", "took", "status", "kind", "weight", "file", "level"}, rows)
}

func answer(q waterfall.Request) string {
	if q.Status == 0 {
		return "none"
	}
	return strconv.Itoa(q.Status)
}

func weight(q waterfall.Request) string {
	if q.Cached != "" {
		return "cached"
	}
	return size(q.Weight)
}

// barWidth is how many characters a waterfall takes.
const barWidth = 32

// bar draws when a request ran: dots while it waited to be sent, then #.
func bar(q waterfall.Request, end float64) string {
	if end <= 0 {
		return strings.Repeat(" ", barWidth)
	}
	at := func(ms float64) int { return min(barWidth, int(ms/end*barWidth)) }
	from := min(at(q.Start), barWidth-1)
	sent := at(q.Start + q.Phases.Queue)
	to := max(at(q.End()), from+1)
	sent = min(sent, to-1)
	return strings.Repeat(" ", from) + strings.Repeat(".", sent-from) + strings.Repeat("#", to-sent) + strings.Repeat(" ", barWidth-to)
}

// Request writes one request in full.
func Request(w io.Writer, d waterfall.Detail, format string) error {
	if err := checkFormat(format); err != nil {
		return err
	}
	if format == JSON {
		return writeJSON(w, d)
	}
	mk := format == Markdown
	var b strings.Builder
	title := fmt.Sprintf("%s  %s %s", d.ID, d.Method, d.URL)
	if mk {
		title = "# " + md(title)
	}
	fmt.Fprintf(&b, "%s\n\n", title)
	third := "no"
	if d.Third {
		third = "yes"
	}
	table(&b, mk, []string{"field", "value"}, [][]string{
		{"answer", strings.TrimSpace(answer(d.Request) + " " + d.StatusText + " " + d.Error)}, {"kind", d.Kind + " " + d.Mime}, {"weight", weight(d.Request) + ", " + size(d.Size) + " unpacked"},
		{"protocol", orDash(d.Proto)}, {"server", orDash(d.IP)}, {"outside host", third}, {"cache", d.Keep}, {"started", d.At.Format(time.RFC3339Nano)},
	})
	b.WriteString("\n")
	p := d.Phases
	rows := [][]string{}
	for _, x := range []struct {
		name string
		ms   float64
	}{{"queue", p.Queue}, {"lookup", p.DNS}, {"connect", p.Connect}, {"tls", p.TLS}, {"send", p.Send}, {"wait", p.Wait}, {"receive", p.Receive}, {"total", d.Time}} {
		rows = append(rows, []string{x.name, waterfall.Millis(x.ms)})
	}
	table(&b, mk, []string{"phase", "time"}, rows)
	b.WriteString("\n")
	rows = rows[:0]
	for i, q := range d.Path {
		rows = append(rows, []string{strconv.Itoa(i + 1), q.ID, waterfall.Millis(q.Start), waterfall.Millis(q.Time), clip(q.URL, 90)})
	}
	table(&b, mk, []string{"step", "request", "start", "took", "asked for by the one above"}, rows)
	if len(d.Findings) > 0 {
		b.WriteString("\n")
		rows = rows[:0]
		for _, f := range d.Findings {
			rows = append(rows, []string{f.Level, f.Code, f.Detail})
		}
		table(&b, mk, []string{"level", "finding", "detail"}, rows)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Hosts lists server names.
func Hosts(w io.Writer, hs []waterfall.Host, format string) error {
	rows := make([][]string, 0, len(hs))
	for _, h := range hs {
		who := "own"
		if h.Third {
			who = "outside"
		}
		rows = append(rows, []string{
			h.Host, who, strconv.Itoa(h.Requests), size(h.Weight), orDash(strings.Join(h.Protos, " ")), strconv.Itoa(h.Connections),
			waterfall.Millis(h.Connecting), waterfall.Millis(h.Wait), waterfall.Millis(h.MaxWait), waterfall.Millis(h.Queue), orDash(strings.Join(h.Flags, " ")),
		})
	}
	return list(w, format, hs, []string{"host", "whose", "requests", "weight", "protocol", "connections", "connecting", "median wait", "longest wait", "longest queue", "findings"}, rows)
}

// Cache lists static files with what their headers allow.
func Cache(w io.Writer, r *store.Recording, format string) error {
	files := r.Files()
	rows := make([][]string, 0, len(files))
	for _, f := range files {
		again := "no"
		if f.Checked {
			again = "checked only"
		} else if f.Again {
			again = "yes"
		}
		rows = append(rows, []string{clip(f.Host+f.Path, 70), f.Kind, size(f.Weight), f.Keep, again, strconv.Itoa(f.Loads), strconv.Itoa(f.Cached), orDash(f.Level)})
	}
	return list(w, format, files, []string{"file", "kind", "weight", "lifetime", "again a day later", "downloads", "from cache", "level"}, rows)
}

func delta(m waterfall.Measure) string {
	if m.Before <= 0 || m.After < 0 {
		return "-"
	}
	return fmt.Sprintf("%+.0f%%", (m.After-m.Before)/m.Before*100)
}

func amount(unit string, v float64) string {
	switch {
	case v < 0:
		return "-"
	case unit == "ms":
		return waterfall.Millis(v)
	case unit == "bytes":
		return size(int64(v))
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

// Compare writes two page loads side by side. Files that stayed the same
// are only counted.
func Compare(w io.Writer, c waterfall.Comparison, format string) error {
	if err := checkFormat(format); err != nil {
		return err
	}
	if format == JSON {
		return writeJSON(w, c)
	}
	mk := format == Markdown
	var b strings.Builder
	title := c.Before.Title
	if c.After.Title != title {
		title += " > " + c.After.Title
	}
	if mk {
		title = "# " + md(title)
	}
	fmt.Fprintf(&b, "%s\n\n", title)
	rows := [][]string{}
	for _, m := range c.Measures {
		rows = append(rows, []string{m.Name, amount(m.Unit, m.Before), amount(m.Unit, m.After), delta(m)})
	}
	table(&b, mk, []string{"measure", "before", "after", "change"}, rows)
	b.WriteString("\n")
	rows = rows[:0]
	same := 0
	for _, x := range c.Changes {
		if x.What == waterfall.Same {
			same++
			continue
		}
		rows = append(rows, []string{x.What, clip(x.File, 70), x.Kind, size(x.BeforeWeight), size(x.AfterWeight), waterfall.Millis(x.BeforeTime), waterfall.Millis(x.AfterTime)})
	}
	if len(rows) > 0 {
		table(&b, mk, []string{"what", "file", "kind", "weight before", "after", "time before", "after"}, rows)
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "%s about the same.\n", plural(same, "file"))
	_, err := io.WriteString(w, b.String())
	return err
}

// Checks lists the findings harlow can raise.
func Checks(w io.Writer, format string) error {
	rows := make([][]string, 0, len(waterfall.Checks))
	for _, c := range waterfall.Checks {
		needs := "-"
		if c.Budget {
			needs = "budget"
		}
		rows = append(rows, []string{c.Level, c.Code, needs, c.Title})
	}
	return list(w, format, waterfall.Checks, []string{"level", "finding", "needs", "title"}, rows)
}
