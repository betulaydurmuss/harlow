# Security policy

## Reporting

Please report problems in private through
[GitHub security advisories](https://github.com/betulaydurmuss/harlow/security/advisories/new).
You will get an answer within a week. The newest release is supported.

## What harlow does and does not do

- It reads HAR files that already exist. It never loads a page, connects
  to a server from a recording or looks a name up.
- It writes nothing except the files `harlow demo` and `harlow scrub -o`
  are asked to create. `scrub -o` refuses to overwrite a file.
- The panel listens on 127.0.0.1:8772 by default. Any other address needs
  `-listen-any` and a token (`-token` or `HARLOW_TOKEN`); the token is
  compared in constant time and every API answer is marked `no-store`.
- The page is served with a strict Content Security Policy: no inline
  script, no inline style, no outside origin.
- Uploads are limited in size (`-max-upload`, 0 turns them off) and in
  number, and are read as they arrive, never written to disk.

## Secrets in recordings

A HAR file holds cookies, tokens and answers in full. While reading one,
harlow

- skips the bodies of requests and answers,
- replaces the values of `Cookie`, `Set-Cookie`, `Authorization` and
  similar headers with their length,
- hides passwords in URLs and the values of query parameters whose names
  say that they are secret, such as `token`, `api_key` or `signature`.

`harlow scrub` writes a copy of the file with the same things taken out.
It goes by names: a secret in a path, in a parameter with a harmless name
or in a header of your own stays. Look the copy over before you publish
it, and treat a file that was shared unscrubbed as leaked: end the
sessions and replace the tokens in it.

## Untrusted input

- At most 20 000 requests and 1 000 pages of a file are kept, 200 headers
  of each message and 2 000 bytes of each value. What is dropped is
  counted.
- Everything in a file can be made up. Control characters and characters
  that change the reading order are replaced before a value is shown, and
  values are always shown as text: in the terminal, in Markdown and in the
  panel.
- `harlow scrub` holds the whole file in memory; the other commands read
  requests one at a time.
