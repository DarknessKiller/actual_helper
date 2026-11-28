package pdfutil

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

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
		if err := api.Decrypt(bytes.NewReader(data), &buf, conf); err != nil {
			return "", fmt.Errorf("decrypt pdf: %w", err)
		}
		zero(data)
		data = buf.Bytes()
	}
	defer zero(data)

	switch method {
	case ExtractionMethodDigital:
		return extractDigital(ctx, data)
	case ExtractionMethodPdftotext:
		return extractWithPdftotext(ctx, data)
	case ExtractionMethodOCR:
		return extractWithOCR(ctx, data)
	default:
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
		reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			ch <- result{err: fmt.Errorf("open pdf: %w", err)}
			return
		}

		var text string
		for i := 1; i <= reader.NumPage(); i++ {
			if ctx.Err() != nil {
				ch <- result{err: ctx.Err()}
				return
			}
			page := reader.Page(i)
			pageText, err := page.GetPlainText(nil)
			if err != nil {
				continue
			}
			text += pageText + "\n"
		}
		ch <- result{text: text}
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
