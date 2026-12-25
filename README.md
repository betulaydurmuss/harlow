<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/wordmark-dark.svg">
  <img alt="harlow" src="docs/assets/wordmark-light.svg" width="460">
</picture>

Finds out why a page is slow from a HAR file. harlow draws the waterfall,
marks the chain of files that held up the first paint, checks what
browsers may cache, and compares a page before and after a change.

[![ci](https://github.com/betulaydurmuss/harlow/actions/workflows/ci.yml/badge.svg)](https://github.com/betulaydurmuss/harlow/actions/workflows/ci.yml)
[![codeql](https://github.com/betulaydurmuss/harlow/actions/workflows/codeql.yml/badge.svg)](https://github.com/betulaydurmuss/harlow/actions/workflows/codeql.yml)
![Go 1.25](https://img.shields.io/badge/go-1.25-16161a)
[![MIT](https://img.shields.io/badge/license-MIT-5f5f68)](LICENSE)

## What it does

Every browser can save a page load as a HAR file (developer tools,
Network, save all as HAR). It holds everything needed to explain a slow
page, spread over a few thousand lines of JSON. harlow reads it and gives:

- **the waterfall** of each page, with the time every request spent waiting
  in line, connecting, waiting for the server and downloading;
- **the marked chain**: the files that had to arrive one after another
  before the browser could paint, since only a change there makes the first
  paint come sooner;
- **findings**: 23 checks, from render-blocking scripts and requests stuck
  behind six connections to files without a cache lifetime and keys in
  URLs, each with what fixing it would save;
- **caching**: what a visitor who returns a day later has to download again;
- **a comparison** of two recordings, file by file, that sees through hashes
  in file names.

Give it a **budget** and it fails a build when a page gets too heavy or too
slow, or when a new outside host turns up.

harlow only reads files. It never loads a page itself. Bodies are skipped
and cookies, tokens and secrets in URLs are masked while reading, and
`harlow scrub` makes a copy that can be shared. It has no dependencies
beyond the Go standard library.

## Architecture

```mermaid
flowchart LR
    F[HAR files<br/>disk, stdin, upload] --> H[har<br/>stream, mask]
    D[demo<br/>model browser] --> H
    H --> W[waterfall<br/>pages, causes, checks]
    C[cache<br/>RFC 9111] --> W
    B[budget] --> W
    W --> O[report<br/>table, json, markdown]
    W --> S[panel<br/>API + SSE]
    F --> X[scrub<br/>a copy to share]
```

How causes are found, how the chain is worked out, when each check fires
and what is a guess is described in
[docs/architecture.md](docs/architecture.md).

## Screenshots

One page load. The names marked yellow and the black line are the chain
that held the first paint: two redirects, a slow page, then a large script.
Under some numbers stands the budget they broke.

![The waterfall of a page](docs/screenshots/load.png)

One request, with its phases, its findings and how the browser got there.

![One request](docs/screenshots/request.png)

The same page before and after it was tidied up, on one scale of time.

![Two recordings compared](docs/screenshots/compare.png)

| | |
|---|---|
| ![Findings](docs/screenshots/findings.png) | ![Cache](docs/screenshots/cache.png) |
| ![Hosts](docs/screenshots/hosts.png) | ![Budget](docs/screenshots/budget.png) |
| ![Recordings](docs/screenshots/recordings.png) | ![About](docs/screenshots/about.png) |

## Install

```sh
go install github.com/betulaydurmuss/harlow/cmd/harlow@latest
```

Or download a binary from the [releases](https://github.com/betulaydurmuss/harlow/releases).

## Usage

```sh
# What is slow, broken or badly cached
harlow audit page.har

# Against a budget; exit 1 when a page is over it
harlow audit -budget site.budget -fail-on bad page.har

# Only one kind of finding, or a report for a ticket
harlow audit -code render-blocking page.har
harlow audit -format markdown page.har > audit.md

# The pages in a recording, and one of them as a waterfall
harlow pages page.har
harlow requests -page p1 page.har

# One request with its phases and what caused it
harlow request -id r25 page.har

# Servers, and how long static files may be kept
harlow hosts page.har
harlow cache page.har

# Before and after a change
harlow compare before.har after.har

# A copy without cookies, tokens and bodies
harlow scrub -o clean.har page.har

# A budget that today's pages just meet
harlow budget -from page.har > site.budget

# The panel, on your files or on the demo
harlow serve before.har after.har
harlow serve -demo
```

`harlow requests` draws in the terminal, dots for time in line:

```
REQUEST  WATERFALL                         START  TOOK   STATUS  KIND      WEIGHT   FILE
r3         ############                    199ms  832ms  200     document  26 KB    www.shop.example /
r5                     #######             1.0s   487ms  200     script    412 KB   static.shop.example vendor.js
r17                    ....###             1.0s   488ms  200     image     99.2 KB  photos.shop.example teaser-6.jpg
```

The panel opens on http://127.0.0.1:8772. Exit codes are 0 for done, 1 for
an error or a finding named by `-fail-on`, and 2 for wrong usage.

## Budget

```
# What the shop expects of its pages.
first-party shop.example *.shop.example
third-party fonts.typehouse.example tags.metrics.example

max-load 3s
max-first-byte 900ms
max-requests 45
max-weight 1.5MB
max-script 400KB
```

| Statement | Meaning |
|---|---|
| `first-party HOST...` | the site's own hosts; `*.example.com` covers all below |
| `third-party HOST...` | outside hosts that may be used; any other is reported |
| `max-load`, `max-first-byte` | the longest a page may take |
| `max-requests`, `max-hosts` | the most a page may use |
| `max-weight`, `max-script`, `max-image` | the most a page may weigh on the network |
| `max-wait 600ms` | the longest a server may take to answer |
| `max-queue 300ms` | the longest a request may wait for a connection |
| `max-blocking 1s` | the longest styles and scripts may hold the first paint |
| `max-depth 4` | the most files that load one after another |
| `heavy-image 300KB` | images above this are reported |
| `min-cache 7d` | the shortest lifetime of static files |

The last six have the defaults shown; page limits apply only when set.

## Container

```sh
docker build -t harlow .
docker run --rm -p 127.0.0.1:8772:8772 -e HARLOW_TOKEN=change-me \
  -v "$PWD/recordings:/recordings:ro" harlow \
  serve -addr 0.0.0.0:8772 -listen-any '/recordings/*.har'
```

[deploy/docker-compose.yml](deploy/docker-compose.yml) does the same with a
read-only file system and no capabilities.

## Limits

- A HAR file does not say which files block painting. harlow goes by the
  priority Chrome writes down; for other browsers only style sheets count.
- One recording is one sample. Record a page a few times before trusting a
  small difference.
- Without a budget, a host counts as the site's own when the last two
  labels of its name match the page's.
- Savings are estimates, not measurements.

## Development

```sh
make build   # bin/harlow
make test    # with the race detector
make lint    # golangci-lint
```

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
