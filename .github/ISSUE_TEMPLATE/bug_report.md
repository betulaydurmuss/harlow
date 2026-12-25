---
name: Bug report
about: A HAR file read wrong, a finding that is not right, or a crash
labels: bug
---

**What happened**

**What you expected**

**The browser or tool that wrote the file**, with its version

**The entry of the request**, if one is read wrong. Run the file through
`harlow scrub` first and replace the names in it; HAR files hold cookies
and tokens.

**The output** (of `harlow request -id r1 -format markdown page.har`, or
`harlow audit -format markdown page.har`), also with names replaced

**Version** (`harlow version`) and OS:
