# OCR on OCRia-nano-1 via LiteParse

## Problem

Scanned `hsbccredit` statements are OCR'd by shelling out to `tesseract` once per
rendered page/strip. That path needs three moving parts of our own:

1. `pdfinfo -` for the page count, `pdftocairo -png` per page, and a strip splitter
   (stdlib `image/png`) for pages taller than 4000 px.
2. A 200 DPI render, which is below what modern line detectors expect.
3. Tesseract's own layout analysis, which is the weakest part of the pipeline: it
   was the accuracy floor in every benchmark we looked at.

[OCRia-nano-1](https://huggingface.co/llamaindex/OCRia-nano-1) is an 8.1 M-parameter
CPU document-parsing stack from LlamaIndex (line detector + per-line script router +
Latin/world/RTL/CJK recognizers + LayoutNet, ONNX). It is not a standalone model: it
is run by [LiteParse](https://github.com/run-llama/liteparse) (`lit` CLI), which
renders pages, runs the models, merges the OCR text with the PDF text layer and
writes text/JSON/markdown. LiteParse + OCRia scores 59.2 on ParseBench-2 against
48.7 for LiteParse + Tesseract, and OCR alone 51.2, at roughly half the time per
page.

## Design

### Approach

`pdfutil` calls `lit parse -` with `--format text --ocr-backend ocria-nano` through
`exec.CommandContext`, with the PDF on **stdin** and text read from **stdout**. There
is no Go binding for the ONNX models (they run in ONNX Runtime, CGO), and the
project builds `CGO_ENABLED=0`, so a subprocess stays the right seam: cancellable
through the context, no leaked C memory, and nothing touches disk.

Because LiteParse takes the whole PDF, everything we built around tesseract goes away:
page counting, page rendering, DPI choice and the tall-page strip split.
`--num-workers 1` keeps the old one-page-at-a-time memory profile, so a 32 MiB
upload cannot fan out into N parallel page renders on a shared host.

| | Before | After |
|---|---|---|
| OCR call | `tesseract stdin stdout -l eng+msa` per strip | `lit parse - --format text --ocr-backend ocria-nano --num-workers 1 --quiet` per document |
| Page count | `pdfinfo -` | LiteParse |
| Rendering | `pdftocairo -png -r 200` per page | LiteParse (250 DPI with the OCRia backend) |
| Tall pages | stdlib PNG strip split + overlap | LiteParse |
| Text layer | ignored, every page re-OCR'd | merged with the OCR text by LiteParse |
| Failure | page/strip warning, partial text | one error, surfaced to the service |

`--- Page N ---` separators stay in the extracted text. Line-oriented providers skip
them like any other non-transaction line.

The Python `lit` package ships its own `pdfium` and ONNX Runtime, so the runtime
image also loses tesseract and gains `lit` + the `ocria-nano` model package
(`lit models pull ocria-nano`, sha256-checked at build time — no network on start).

### Files

| File | Change |
|---|---|
| `internal/pdfutil/ocr.go` | `ocrImage` (tesseract) → `ocrPDF` (`lit parse -`) |
| `internal/pdfutil/extract.go` | `extractWithOCR` is one call; `pdfPageCount`, `renderPagePNG`, `ocrPNG`, `maxStripHeight`, `stripOverlap`, `pagesRe` deleted |
| `internal/pdfutil/extract_memory_test.go` | OCR specs moved to a scanned fixture; strip spec deleted; missing-`lit` spec added |
| `internal/pdfutil/testdata/scan_statement.pdf` | synthetic image-only statement (no text layer) for the OCR specs |
| `internal/providers/hsbccredit/ocr_test.go` | scanned PDF → OCR → `ParsePDFText` → two reports |
| `Dockerfile` | runtime stage `python:3.13-slim` + `poppler-utils` + `lit` + models, tesseract gone |
| `AGENTS.md`, `README.md`, `CHANGELOG.md` | OCR description |

### Tests

- `ExtractText(..., ExtractionMethodOCR)` on a scanned (image-only) PDF returns the
  statement rows, one transaction per line — asserted with
  `(?m)^17 MAY\s+17 MAY\s+PAYMENT - RECEIVED\s+259\.00CR$`, so a column-per-line
  layout change fails the spec.
- The same call on the born-digital fixture still returns its text.
- `TMPDIR` stays empty (RAM-only invariant).
- A missing `lit` binary returns an error naming the command.
- The hsbccredit suite runs the whole seam and asserts two reports with the right
  dates, signs and notes.
- OCR specs skip when `lit` is not installed (CI), like the existing `pdftotext` spec.

## Risks

- **Licence.** The OCRia-nano-1 weights are under the OCRia-nano-1 Model License
  (AI Pubs Open RAIL-M): free for research, personal use and commercial use under
  $2 M revenue and funding; a commercial licence is required above that and for any
  OCR/document-parsing product competing with LlamaParse/LlamaCloud. LiteParse
  itself is Apache-2.0.
- **Model accuracy.** Benchmarks favour OCRia over tesseract, but statement fonts
  vary; a scanned statement is still only as good as its scan. The OCR text is
  parsed by the same regexes as before, so a missed amount is a missing row, not a
  wrong sign.
- **Image size.** Debian slim + Python + ~58 MB of models replaces alpine +
  tesseract; the runtime image grows accordingly. The `lit` pip wheel is published
  for glibc on all arches and for musl on x86_64 only, hence Debian rather than
  alpine.
- **Version pin.** The OCR output depends on `liteparse` and the model package, so
  the Dockerfile pins `liteparse==2.21.4`; `lit models pull ocria-nano` then installs
  the model package version that release ships, sha256-checked.
