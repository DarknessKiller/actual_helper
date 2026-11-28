# Changelog

Notable changes to Actual Helper. Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Releases before 0.8.0 are documented in [GitHub Releases](https://github.com/DarknessKiller/actual_helper/releases).

## [Unreleased]

## [0.11.0] - 2026-11-28

### Changed

- OCR now runs LiteParse's `lit parse` with the [OCRia-nano-1](https://huggingface.co/llamaindex/OCRia-nano-1) backend instead of tesseract: the detector, per-line script router and recognizers OCR scanned `hsbccredit` statements and merge the result with the PDF text layer in one pass.
  - `pdfutil` hands the whole PDF to `lit` on stdin and reads text from stdout, so page counting (`pdfinfo`), page rendering (`pdftocairo`) and the tall-page strip splitting are gone.
  - The runtime image moves from alpine to `python:3.13-slim` for the `lit` pip wheel and pulls the `ocria-nano` model package at build time; tesseract is no longer installed.

## [0.10.0] - 2026-11-02

### Changed

- Every Go error is returned or logged with `slog`; `_` is never an error sink, enforced by `errcheck.check-blank`.
- golangci-lint runs locally and in CI with test files, `gofmt` and `goimports` in scope.
- `CODING_STANDARDS.md` states the error, logging, layer, handler, test and synthetic-data rules; `AGENTS.md` gains a five-step routine that points at it.
- Test fixtures carry synthetic placeholders and round amounts instead of statement values.

## [0.8.1] - 2026-09-25

### Fixed

- Web UI: the provider dropdown was unreadable on Linux Chromium — the popup list rendered white text on white in the dark and amoled themes.
  - Blink only uses a `<select>`'s own `background-color` for the popup list when it is fully opaque; the field background was translucent, so it fell back to a white list while keeping the select's near-white text color.
  - The select now uses an opaque per-theme background; macOS and Windows were never affected.
## [0.8.0] - 2026-09-19

Supersedes `v0.8.0-rc1`.

### Changed

- Conversion is now RAM-only: uploaded files, rendered PDF pages, and output CSVs never touch disk.
  - PDF extraction reads from memory (`pdf.NewReader`); `pdftotext`, `pdftocairo`, and `tesseract` are driven through stdin/stdout.
  - OCR strips are cropped with the Go standard library; ImageMagick is no longer part of the runtime image.
  - Multipart uploads are parsed in memory and capped at 32 MiB; larger files return `413` instead of being spooled to `os.TempDir`.
- Provider logs mask account/card numbers, keeping the last 4 digits (`**** **** **** 3456`).

### Fixed

- OCR: pages taller than the strip height no longer loop forever.
- OCR: oversized uploads now fail with `413` instead of being silently written to disk.

### Security

- No statement data is written to temp files or logs.
- Upload, output, and decrypted PDF byte buffers are zeroed after each request.
- Statement content (text previews, skipped-row descriptions/amounts, filenames) removed from logs.

### Dependencies

- Go module dependencies updated to the latest versions.

