# Agent Instructions

## Default routine

1. Read `CODING_STANDARDS.md` before changing a `.go` file. It holds this repo's Go style,
   error, logging, layer, helper ownership and test rules.
2. Locate the code with CodeGraph when `.codegraph/` exists; run `codegraph init` at the
   repo root when it is missing.
3. Change the smallest thing that satisfies the task: return every error or log it with
   `slog`, never sink it in `_`.
4. Verify before handoff with the `change-verification` skill: a fresh subagent checks
   every changed line against the standards and runs the Verify block; fix every blocker
   and hand off only on PASS.

## Project

A Go web server (Fuego) that converts bank/fintech transaction files (CSV or PDF) into Actual Budget-compatible CSV format. Designed for multiple providers.

Conversion is server-side: the browser uploads the raw file to `POST /convert/{provider}` and the server parses it and returns Actual Budget CSV. Raw transaction documents do reach the server — there is no client-side parsing.

### Tech Stack

* Go 1.27 (module directive `go 1.27`, toolchain `go1.27.0`)
* Fuego
* Ginkgo/Gomega

---

## Architecture

Follow strict layer separation:

```text
Handler
  ↓
Service
  ↓
Provider (interface)
```

### Handlers

Responsibilities:

* Parse HTTP requests
* Validate request payloads
* Call services
* Return HTTP responses

Handlers MUST NOT:

* Access providers directly
* Contain business logic
* Execute file processing

### Services

Responsibilities:

* Business logic
* Validation beyond transport concerns
* Orchestration between providers
* File processing (PDF/CSV routing)

Services MAY:

* Access the provider registry
* Access the config loader
* Perform transformations
* Log process flow
* Return domain errors

### Providers

Responsibilities:

* Parse provider-specific file formats (CSV, PDF)
* Map provider-specific fields to ActualBudgetReport
* Persistence logic for provider-specific parsing rules

Providers MUST NOT:

* Contain HTTP concepts
* Know about the service layer
* Handle file format detection (PDF vs CSV)

### Models

* `ActualBudgetReport` is the single output model in `internal/models`
* Each provider keeps its own input model in its package
* Avoid duplicate DTOs

---

## Conventions

### PDF Extraction Pattern

`ledongthuc/pdf` extracts table content **column-by-column** — each cell value is on its own line, not row-by-row. Test data must use columnar format:

```
1/5/2026
Success
Payment
111111
Merchant A
222222
RM34.00
RM5.10
```

Not row-wise:
```
1/5/2026 Success Payment 111111 ...
```

### Marker Detection

Use `strings.LastIndex` to skip header lines containing the marker as a substring. The TNG PDF has "TNG WALLET TRANSACTION HISTORY" (header) before "TNG WALLET TRANSACTION" (table). Using `strings.Index` matches the header first — use `LastIndex` to find the actual table.

### Reference Token Detection

`isReferenceToken` catches:
- 10+ all-digit tokens
- 14+ chars with 8+ leading digits + letters (YYYYMMDD-prefixed reference IDs)
- Letter prefix followed by only digits (e.g. "ABC123")
- Known prefixes: TNGD, TNGQR, TNGOW

It does NOT catch short all-digit tokens (table/order numbers like "1314") or tokens with interspersed non-digit characters after the first digit.

### Payee

Always empty in `ActualBudgetReport`. Description value goes in `Notes`.

### Credit/Debit Detection (TNG)

`isCredit()` returns true for: `Reload`, `Receive from Wallet`, `DUITNOW_RECEIVEFROM`, `Refund`, `GO+ Daily Earnings`, `GO+ Cash In`. Credits are positive amounts, debits are negative.

### Config Lifecycle (session-scoped)

Providers are statically compiled into the binary and **always active** (registered in `cmd/app/main.go`). Config is **tuning only** — exclude/include keywords, category rules, account mappings — and is **session-scoped**: each visitor's rules are stored in `config.Loader.sessions` under their `ah_sid` cookie and expire after 24 h (lazy eviction; no background goroutines, no file polling). There is no provider unload, no plugin/.so/WASM.

Endpoints:

* `GET /config` — download the sample config file at `PROVIDER_CONFIG_PATH` (`application/json`); 404 when the path is empty or unreadable. The file is read on demand and **never auto-applied**.
* `POST /config` — upload a user config JSON `{global, providers}`. Validated by unmarshalling into the config struct; invalid JSON or empty body → 400 (the session's stored rules stay untouched); a **new** session id when the store is full → 429 (`ErrTooManySessions`, cap 1024); an existing session can always update. On success the rules are stored under the caller's session id (cookie issued on first POST, HttpOnly+SameSite=Lax). No authentication: session rules can only change that session's conversions.
* `DELETE /config` — clears the caller's own session rules; a no-op without a valid cookie.

On `/convert/{provider}` the handler stamps the session id into the request context (`services.WithSessionID`). `ConvertService.providerFor` looks up `SessionProviderConfig(sid, name)`: when empty → the shared registry singleton; when non-empty → a **fresh provider instance** built from the registered `bootstrap.ProviderFactory` carrying that session's merged rules, so the shared singleton stays pristine and concurrent users cannot leak rules into each other.

### Hot-Reload

No background goroutines and no file-mtime polling (the old per-request `os.Stat`/`ReadFile`/`json.Unmarshal` path is gone). The service calls `loader.SessionProviderConfig(sid, name)` — a memory read under the loader's mutex — and pushes the merged rules to the provider via `ConfigurableProvider.Reload()` **before each request** (`services/convert.go:providerFor`). A `POST /config` therefore takes effect on the next request with zero delay.

Rejected uploads — invalid JSON is returned as a 400 by the handler and leaves the current in-memory config untouched; providers keep their existing tuning.

### Shared Mapping

`toActualReports()` is a shared mapper used by both `ParseCSV` and `ParsePDFText`. It handles filtering (non-Success status, filtered descriptions via `shouldSkip`), date parsing, credit/debit sign, categorization (via `matchCategory`), and `ActualBudgetReport` construction.

### Filtering Rules

Providers use `shouldSkip()` via `rule.Engine`. When `include_keywords` are configured (merged from global + provider config), they act as a **whitelist**: only rows matching any include keyword pass through; everything else is skipped. When `include_keywords` is empty, exclude-only filtering applies (matching `exclude_keywords` are skipped). No config and no keywords → nothing is filtered.

### Auto-Categorization

Providers use `matchCategory()` via `rule.Engine`. Case-insensitive, first match wins. Rules come from the merged `ProviderConfig` (global + provider-specific).

### Sample Provider

`internal/providers/sample/` is a source-only reference implementation of the full contract (`providers.Provider`, `providers.ConfigurableProvider`, `io.Closer`). It parses deterministically with synthetic data — no network, no credentials, no real personal data — and is **not** registered in `cmd/app/main.go`. To activate it, add its factory to the bootstrap map (see `docs/providers.md`). It demonstrates the real contract; it is not a separate architecture.

### Environment Variables

* `PROVIDER_CONFIG_PATH` — path to the sample config file served by `GET /config` (default empty → 404). Never auto-applied.
* `LOG_LEVEL=debug` — enables debug logging
* `RATE_LIMIT_RATE`, `RATE_LIMIT_BURST` — per-IP token bucket (defaults 10/min, burst 10)
* `RATE_LIMIT_TRUST_PROXY=true` — trust `X-Forwarded-For` / `X-Real-IP`; set only when a
  reverse proxy you control sits in front, otherwise clients can spoof their budget

---

## Testing

Use:

* Ginkgo
* Gomega
* httptest

### OCR via LiteParse (`lit`) subprocess

OCR (`hsbccredit`) shells out to LiteParse's `lit parse` CLI via `exec.CommandContext`, pointed at the OCRia-nano-1 backend (`--ocr-backend ocria-nano`). LiteParse takes the whole PDF on stdin: it renders pages, runs the OCRia detector, script router and recognizers, merges the result with the PDF text layer, and writes text to stdout. Nothing touches disk, and the subprocess is cleanly cancellable on context timeout (no stuck-forever, no leaked C memory). The project builds with `CGO_ENABLED=0` — the model files are ONNX data, not a Go binding. The runtime image must have the `lit` CLI plus the `ocria-nano` model package pulled (`lit models pull ocria-nano`, see Dockerfile runtime stage).

Page rendering, PDF page counting and the old tall-page strip splitting are gone: LiteParse does all of that itself, so `pdfutil` only carries the CLI call (`internal/pdfutil/ocr.go`). Local runs and the OCR specs need `pip install liteparse` and `lit models pull ocria-nano`; the specs skip when `lit` is absent.

### Data Privacy

Test data is synthetic. A statement pasted into a session is a real person's data, so replace
every name, address, item, card/account number and amount with a placeholder from
`CODING_STANDARDS.md#test-data-is-synthetic` before it reaches a spec, a `testdata` file or a
string literal. Amounts are round ringgit (`10.00`); cents belong only to a spec about cents.
A pasted PDF is never committed.

### Success Paths

* Expected behavior
* Happy path requests

### Failure Paths

* Validation failures
* Repository failures
* Service errors
* Upstream errors

### Edge Cases

* Empty inputs
* Missing fields
* Duplicate data
* Boundary conditions
* Nil/zero values

### Handler Tests

Use `httptest` to verify:

* Status codes
* Response bodies
* Error handling
* Request validation

---

## Task Workflow

For EVERY assigned task:

1. Use brainstorming skill, write spec to `docs/superpowers/specs/`
2. Complete implementation
3. Update task status
4. Verify tests pass

---

## Code Quality Rules

* Prefer simple solutions.
* Keep functions focused.
* Follow existing project conventions.
* Avoid premature abstractions.
* Do not introduce new dependencies without justification.
* Add tests for all new behavior.
* Preserve backward compatibility unless explicitly instructed otherwise.

---

## Deliverables

For each task provide:

1. Summary of changes
2. Files modified
3. Tests added
4. Test results
5. For a new or changed helper, the package, standard-library and shared-owner search result
6. Follow-up recommendations

<!-- CODEGRAPH_START -->
## CodeGraph

In repositories indexed by CodeGraph (a `.codegraph/` directory exists at the repo root), reach for it BEFORE grep/find or reading files when you need to understand or locate code:

- **MCP tools** (when available): `codegraph_explore` answers most code questions in one call — the relevant symbols' verbatim source plus the call paths between them. `codegraph_node` returns one symbol's source + callers, or reads a whole file with line numbers. If the tools are listed but deferred, load them by name via tool search.
- **Shell** (always works): `codegraph explore "<symbol names or question>"` and `codegraph node <symbol-or-file>` print the same output.

If there is no `.codegraph/` directory, skip CodeGraph entirely — indexing is the user's decision.
<!-- CODEGRAPH_END -->
