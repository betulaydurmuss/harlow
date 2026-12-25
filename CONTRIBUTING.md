# Contributing

Thank you for wanting to help.

- Keep to the standard library; harlow has no dependencies and should stay
  that way.
- Run `gofmt`, `make lint` and `make test` before sending a change.
- A new check needs an entry in `internal/waterfall/catalog.go`, a case in
  `TestFindings` that raises it and nothing else, and a request in the
  demo's old shop so that `TestBeforeShowsNearlyEverything` still holds.
- A HAR file that is read wrong needs a case in `internal/har`, cut down to
  the fields that matter, with its names replaced.
- Names and addresses in code, tests and documents come from the
  documentation ranges: `.example`, 192.0.2.0/24, 198.51.100.0/24,
  203.0.113.0/24 and 2001:db8::/32. Never add a recording of a real site.

Commits follow [Conventional Commits](https://www.conventionalcommits.org/).
