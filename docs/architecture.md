# How harlow works

A HAR file lists every request of a page load with the time spent in each
phase. harlow puts the requests back into their pages, works out what
caused each one, and checks timing, headers and sizes against a budget.

```
internal/har        reading HAR files, masking secrets, scrubbing copies
internal/cache      what Cache-Control and its relatives allow
internal/budget     the budget format
internal/waterfall  pages, chains, hosts, checks, comparison, drafts
internal/store      the recordings a command or server works on
internal/report     table, JSON and Markdown output
internal/server     the panel's API, stream and embedded pages
internal/demo       a model browser that records a made-up shop
```

## Reading

The file is read as a stream, one request at a time, and bodies are
dropped at once. Browsers disagree about the format: numbers arrive as
strings or null, `-1` stands for unknown, times have several layouts. All
of that is taken; what is not JSON with a `log` in it is refused.

HAR counts the TLS handshake inside `connect`. harlow takes it out, so
that phases add up. Weight is what crossed the network: Chrome's
`_transferSize` when it is there, or the sizes of head and body.

URLs are masked before they are kept. To still tell two URLs apart that
differ only in a secret, a keyed hash of the full URL is kept beside the
masked one; the key changes with every start.

## Pages and causes

A request belongs to the page it names, or else to the last page started
before it. Its cause is, in this order:

1. the redirect that led to it,
2. the resource the browser names as the initiator, or the first script in
   its call stack,
3. the page's document.

This gives each request a depth. The first request has depth 1.

## The marked chain

A browser paints nothing until the document, its style sheets and its
plain scripts have arrived. HAR does not say which files those are, so
harlow goes by the priority Chrome records: style sheets with a high
priority and scripts with a high priority that no other script asked for,
if they started before DOM ready. Without priorities only style sheets
count.

The last of these files to finish, followed back through its causes to the
first request, is the critical chain. The panel marks it, and its end is
the "unblocked" time. It is a lower bound for the first paint, not a
measurement of it.

## Caching

`internal/cache` follows RFC 9111: `no-store`, `no-cache` and `Vary: *`
first, then `max-age`, then `Expires` against `Date`. When none is there,
browsers may use a tenth of the time since `Last-Modified`; harlow reports
such a file as one without a lifetime and shows the guess.

"A day later" asks of each file whether its copy would still be fresh 24
hours on. If not, it is asked for again; with an `ETag` or `Last-Modified`
date that is a short question, without one a download.

A copy counts as fetched again while fresh only when the same address was
downloaded in full twice in one recording, on two pages, within the
lifetime the first answer gave it.

## Checks

| Finding | When |
|---|---|
| `server-error`, `failed-request` | status 5xx; 4xx or no answer |
| `mixed-content` | `http:` on a page that came over `https:` |
| `secret-in-url` | a query parameter with a telling name and a value |
| `shared-private` | a shared cache may keep an answer that sets a cookie or needed a login |
| `over-budget` | a page above a limit of the budget |
| `slow-server` | send to first byte longer than `max-wait` |
| `queued` | held back longer than `max-queue` |
| `render-blocking` | the unblocked time is more than `max-blocking` after the document |
| `deep-chain` | more than `max-depth` files in a row before the load event |
| `redirects` | before a document, or two and more before any file |
| `no-lifetime`, `short-lifetime` | the site's own static files; shorter than `min-cache` |
| `refetched`, `duplicate-request` | downloaded again on a later page, or on the same one |
| `uncompressed` | text from 1 400 bytes on without `Content-Encoding` |
| `heavy-image` | above `heavy-image` |
| `unlisted-host` | an outside host the budget does not name |
| `reconnects` | more than 6 connections to a host over HTTP/1, more than 2 otherwise |
| `old-protocol` | 6 requests or more, all over HTTP/1 |
| `no-validator`, `cookie-weight`, `no-timing` | notes |

A host is the site's own when the budget's `first-party` lines say so.
Without them it is one that shares its last two labels with the page (three
for names such as `example.co.uk`), which is a rough guess.

What a finding would save is an estimate. Text is taken to shrink by 70%
when compressed, and time won in one place may be spent waiting in another.

## Comparing

Two page loads are compared file by file. Parts of a name that look like a
build hash (six or more hex digits with a digit among them) are left out of
the name, so that `app.1f2e3d4c.js` and `app.99aa88bb.js` are one file. A
file counts as changed when its weight differs by more than 5% and 200
bytes.

One recording is one sample: a slow answer may have been bad luck. Record a
page a few times before trusting a difference of a few percent.

## The panel

The server holds each recording as worked out; it does not change, so the
page fetches it once. A stream tells the page when one is added. All text
from a file is set as text, never as markup, and the charts are SVG drawn
in the page without a library.
