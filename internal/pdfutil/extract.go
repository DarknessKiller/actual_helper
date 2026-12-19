package pdfutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// ErrDecrypt marks a password-protected PDF that could not be opened, so the
// HTTP layer can answer 400 instead of 500.
var ErrDecrypt = errors.New("pdf decryption failed")

type ExtractionMethod string

const (
	ExtractionMethodDigital   ExtractionMethod = "digital"
	ExtractionMethodPdftotext ExtractionMethod = "pdftotext"
	ExtractionMethodOCR       ExtractionMethod = "ocr"

	timeoutDigital   = 30 * time.Second
	timeoutPdftotext = 60 * time.Second
	timeoutOCR       = 5 * time.Minute
)

// ExtractText extracts text from a transaction PDF entirely in memory.
// No temporary files are written; external tools are driven via stdin/stdout.
func ExtractText(ctx context.Context, data []byte, password string, method ExtractionMethod) (string, error) {
	if password != "" {
		var buf bytes.Buffer
		conf := model.NewDefaultConfiguration()
		conf.UserPW = password
		err := api.Decrypt(bytes.NewReader(data), &buf, conf)
		switch {
		case err == nil:
			zero(data)
			data = buf.Bytes()
		case errors.Is(err, pdfcpu.ErrNotEncrypted):
			// The user typed a password for an unencrypted file; ignore it.
		default:
			zero(data)
			return "", errors.Join(ErrDecrypt, err)
		}
	}

	switch method {
	case ExtractionMethodDigital:
		// The worker outlives a timeout, so it gets its own copy: the caller
		// may wipe the upload buffer the moment this returns.
		workerData := append([]byte(nil), data...)
		zero(data)
		return extractDigital(ctx, workerData)
	case ExtractionMethodPdftotext:
		defer zero(data)
		return extractWithPdftotext(ctx, data)
	case ExtractionMethodOCR:
		defer zero(data)
		return extractWithOCR(ctx, data)
	default:
		zero(data)
		return "", fmt.Errorf("unknown extraction method: %s", method)
	}
}

// zero clears b. Best effort: []byte buffers we own are wiped before they are
// garbage collected, so freed pages do not retain statement data.
func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func extractDigital(ctx context.Context, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutDigital)
	defer cancel()

	// ponytail: ledongthuc/pdf is pure Go, no subprocess to cancel.
	// Wrap in a goroutine so an expired context still returns.
	type result struct {
		text string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		// The library panics on malformed input; an unrecovered panic in this
		// goroutine would kill the process, so convert it to an error.
		defer func() {
			zero(data)
			if r := recover(); r != nil {
				ch <- result{err: fmt.Errorf("pdf parser panic: %v", r)}
			}
		}()
		reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			ch <- result{err: fmt.Errorf("open pdf: %w", err)}
			return
		}

		var text strings.Builder
		for i, n := 1, reader.NumPage(); i <= n; i++ {
			if ctx.Err() != nil {
				ch <- result{err: ctx.Err()}
				return
			}
			page := reader.Page(i)
			pageText, err := page.GetPlainText(nil)
			if err != nil {
				slog.Warn("page text extraction failed", "page", i, "error", err)
				continue
			}
			text.WriteString(pageText)
			text.WriteByte('\n')
		}
		ch <- result{text: text.String()}
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-ch:
		return r.text, r.err
	}
}

func extractWithPdftotext(ctx context.Context, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutPdftotext)
	defer cancel()

	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("pdftotext timeout: %w", ctx.Err())
		}
		return "", fmt.Errorf("pdftotext failed: %w: %s", err, errOut.String())
	}

	return out.String(), nil
}

func extractWithOCR(ctx context.Context, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutOCR)
	defer cancel()

	return ocrPDF(ctx, data)
}
