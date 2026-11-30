# Security

Ghostlint is a static site. Your automations are checked by WebAssembly inside your browser: they are never uploaded, there is no server-side code, no account, no analytics and no third-party request.

## Threat model

| Threat | Where it could come in | Mitigation | Tested by |
|---|---|---|---|
| YAML bombs ("billion laughs") | Pasted YAML | Anchors and aliases are refused outright, so nothing can expand | `TestRefusesUnsafeOrUnsupported`, unit test with an alias bomb |
| Object construction, file inclusion | `!!python/object`, `!include`, `!secret` tags | All tags are refused; the parser only produces strings, maps and lists | Go and unit tests |
| Denial of service (huge or deep input) | Pasted YAML | 200 KB (checked in the worker and again in Go), 6,000 lines, depth 24, 60,000 values, 2,000-character values, 40 automations, 48 entities; the search stops at 60,000 states by default and 150,000 at most | `TestBoundsAreEnforced`, `TestStateBudgetIsRespected`, browser test with a 205 KB paste |
| Crashes on malformed input | Anything | The parser and checker are fuzzed; `Check` recovers from any panic and returns an error instead | `FuzzParseNeverPanics`, `FuzzCheckNeverPanics` (also run in CI) |
| Script injection (XSS) | Aliases, entity ids and messages echoed back | Everything is inserted with `textContent`; entity ids must match `[a-z0-9_]+.[a-z0-9_]+` | browser test pasting HTML and SVG payloads |
| Inline code or third-party scripts | The HTML | CSP `default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; ...`; no inline scripts, styles or handlers; fonts and three.js self-hosted | browser tests check the CSP and the served HTML on every page |
| Data leaving the browser | Network | `connect-src 'self'`; the only fetch is the wasm file; `no-referrer` | browser tests fail on any non-local request |
| Supply chain | Packages | No Go dependencies; npm versions pinned with a lockfile; `npm audit` in CI | CI |

## Security review notes

Before publishing I tried: alias bombs, Python object tags, `!include`/`!secret`, NUL bytes, 5,000 unclosed brackets, a 210 KB file, deep nesting, HTML and SVG in aliases and entity ids, templates, and the largest valid house. Fixes that came out of it:

- **Fuzzing found a crash** in the parser on `{a: }` (an empty value inside a flow map). It is fixed, and the input is kept as a regression seed.
- **A state budget of 400,000 took 9 s and over 500 MB in the browser.** The budget is now 60,000 by default and 150,000 at most, and the per-move bookkeeping reuses its maps, so the worst case takes about 3 s.

## Reporting a problem

Please use GitHub's **Security → Report a vulnerability** on this repository, or email **reihaneh26686@gmail.com** with "Ghostlint security" in the subject, with steps to reproduce. I aim to reply within a week. Please don't open a public issue for anything exploitable.
