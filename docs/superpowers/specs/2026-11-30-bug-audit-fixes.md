# Bug audit fixes (2026-11-30)

## Goal

Fix the defects found by a full-codebase audit without weakening the project's privacy
properties: uploads stay in memory, statement data is never logged or written to disk, and
session rules cannot leak between visitors.

## Findings and fixes

| # | Defect | Fix |
|---|--------|-----|
| 1 | `/config` upload read the whole body with no cap | `http.MaxBytesReader` at 1 MiB, 413 on overflow |
| 2 | `SessionProviderConfig` merged session account mappings into the loader's global map, so one visitor's mapping leaked into other sessions and into the global rules | `mergeAccountMappings` always builds a fresh map |
| 3 | A full session store rejected updates from an existing session | capacity check only rejects a *new* session id |
| 4 | Provider/domain errors surfaced as 500 | sentinels `ErrProviderNotFound`, `ErrUnsupportedContentType`, `ErrUnsupportedFormat`, `ErrDecrypt`; handler maps them to 404/415/400 |
| 5 | Content-type dispatch used a case-sensitive `Contains` and rejected PDFs sent with a generic type | `isPDFUpload` sniffs `%PDF-` in the first 1 KiB; `isCSVUpload` accepts CSV-ish and generic types |
| 6 | Digital PDF extraction wiped the buffer while the worker goroutine could still read it, and per-page failures were silent | the worker gets its own copy (and wipes it); the caller wipes the upload buffer; failed pages logged with `slog.Warn` |
| 7 | `/config` bypassed the rate limiter because it registered directly on `server.Mux` | `RegisterConfigRoutes` takes an `http.Handler`; `main.go` wraps it with `ratelimit.Middleware` |
| 8 | Result panel kept stale state between conversions | wrapped in `{#key lastConversion.id}` |
| 9 | History grew without bound and trusted stored JSON | 50-entry cap, `Array.isArray` guard |
| 10 | Frontend expected an `applied` field the server no longer sends | `uploadConfig` returns `Promise<void>` |
| 11 | Dev server had no proxy for `/config` and `/version` | proxy entries added |
| 12 | `ConfigPanel` hid Unload after reload although the server session (24 h cookie) still holds rules | Unload always rendered; it clears the server session |
| 13 | Invalid `RATE_LIMIT_RATE`/`RATE_LIMIT_BURST` produced a zero rate/burst that blocked or never limited | values <= 0 fall back to defaults with a warning |
| 14 | GX year-less dates on a January statement always got the statement year | a December date on a January statement rolls back one year |
| 15 | HLB debit parsing stopped at the first three-blank-line page break | flush the current transaction and keep parsing |
| 16 | Total multipart body was unbounded even though the file part was capped | `http.MaxBytesReader` at file cap + 1 MiB |

Unused `useApiStore.ts` deleted.

## Privacy review

- Error details returned to the client echo the error string only; no statement text,
  password, session id or account number is added.
- No new logging of user data; the new `slog.Warn` logs page index and parser error only.
- Session rules remain in memory and are keyed by the `ah_sid` cookie; the capacity and
  merge fixes remove two ways rules could cross sessions.
- Uploads are still parsed in memory and buffers are zeroed after use.

## Helpers searched

- `mergeAccountMappings` — uses `maps.Copy` for both loops; the fresh-map wrapper stays next
  to the loader because the "never mutate the global map" rule is local to session merging.
- `providers.UnsupportedFormat` — shared sentinel builder in the provider package, used by
  all six providers; no duplicate.
- `isPDFUpload` / `isCSVUpload` — no existing sniff helper. `bytes.Contains` and
  `mime` are standard, but the service is the layer that routes format, so the helpers
  stay there.
- `uploadHTTPError` / `convertHTTPError` — handler-local mapping; no shared mapper existed.
- `extractStatementMonthYear` / `dateWithInferredYear` — the date owner is
  `internal/dateutil`, and `dateutil.FormatDate` exists, but its `month > statement month`
  rule would move early-June transactions on a May statement into the previous year, which
  the existing GX fixtures forbid. The GX-local rule is kept and documented in code.

## Second audit (same PR)

A second read-only audit over the providers, server core and frontend found these
pre-existing defects; they are fixed in the same branch.

| # | Defect | Fix |
|---|--------|-----|
| 17 | A password sent with an unencrypted PDF made `api.Decrypt` fail, so a plain statement was rejected | `errors.Is(err, pdfcpu.ErrNotEncrypted)` is ignored; the file is parsed as-is |
| 18 | `ledongthuc/pdf` panics on malformed input, and a panic in the digital worker goroutine killed the process | `recover()` in the worker converts the panic to an error |
| 19 | An early-January transaction on a December GX statement got the statement year (one year too early) | `dateWithInferredYear` rolls forward January → next year when the statement month is December |
| 20 | GX statement headers split by a tab or double space were not parsed | headers are whitespace-normalized before matching |
| 21 | UOB bilingual header (`Statement Date` / `Tarikh Penyata` on separate lines) lost the statement year | regex allows up to 80 chars between the label and the date |
| 22 | HLB columnar fallback always signed amounts as debits, so deposits/interest came out negative | `isColumnarCredit` treats `deposit`/`credit` descriptions as credits (the layout path still reads the real column) |
| 23 | Rate limiter could not sit behind a reverse proxy: every client shared the proxy's bucket | opt-in `RATE_LIMIT_TRUST_PROXY` uses `X-Forwarded-For`/`X-Real-IP`; off by default because the header is spoofable |
| 24 | The visitor map grew without bound under many source IPs | capped at 10 000 entries with arbitrary eviction |
| 25 | `/config` uploads had a 1 MiB cap but the cap was not tied to the 1024-session memory bound | cap lowered to 64 KiB, sized to the session count |
| 26 | `LOG_LEVEL=debug` was documented but never read | `main.go` installs a debug `slog` handler when the variable is `debug` |
| 27 | Embedded frontend detection never fell back: `fs.Sub` cannot fail on an `embed.FS` | `fs.Stat(frontend.FS, "dist")` decides whether to embed or use the dev proxy |
| 28 | Frontend showed a generic error and dropped the server's problem+json detail | `responseError` reads `detail`/`title` |
| 29 | Upload dropzone handled clicks on the remove button, and the remove button was inside the file-input area | remove control moved out of the dropzone; keydown handler ignores child targets |
| 30 | Password field had no label association; config file picker was mouse-only | `for`/`id` pair; `role="button"`, `tabindex`, Enter/Space on the picker |
| 31 | History loaded unvalidated fields including timestamp | typed-field filter plus dedupe; storage writes wrapped in try/catch |
| 32 | CI ignored frontend changes and had no frontend build job | path filters widened to `frontend/**`, `Dockerfile`, `.dockerignore`; `npm ci && npm run build` job added |

Docker still runs as root. A non-root `USER` needs write access for the LiteParse
models/runtime cache; left as a follow-up instead of guessing the paths. `.dockerignore`
was added so `node_modules`, `dist`, `.gocache`, `.git` and `docs` stay out of the build
context.

## Tests

Regression tests were added for findings 1, 2, 3, 4, 5, 13, 14, 15, 16, including the
total multipart cap (413), decrypt failure (400), the `%PDF-` magic sniff, and the invalid
rate fallback. Finding 6 (buffer ownership) is covered by the `-race` run of `pdfutil`,
`services` and `handlers`; its per-page logging is inspection-only.

Second-audit tests: an unencrypted PDF with a password (17), GX January rollover and a
tab-separated header (19, 20), the UOB bilingual header (21), HLB `IBG CREDIT` sign (22),
trusted-proxy keying (23), `RATE_LIMIT_*` fallbacks (13), and `/config` rate-limit wiring
(7). Frontend build was not run because `frontend/node_modules` is absent, so the new CI
frontend job is unverified locally; OCR specs skip when `lit` is not installed.
