package pdfutil

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// ocrPDF runs LiteParse's `lit parse -` subprocess with the OCRia-nano-1
// backend (detector + script router + recognizers). Unlike the old tesseract
// call, LiteParse takes the whole PDF: it renders pages, OCRs them and merges
// the result with the PDF text layer itself, so no page rendering happens here.
// A subprocess stays cleanly killable via context cancellation, and the PDF
// arrives on stdin with text leaving on stdout — nothing touches disk.
func ocrPDF(ctx context.Context, data []byte) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "lit", "parse", "-",
		"--format", "text",
		"--ocr-backend", "ocria-nano",
		// One worker keeps peak memory at one rendered page per request.
		"--num-workers", "1",
		"--quiet",
	)
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("lit parse timeout: %w", ctx.Err())
		}
		return "", fmt.Errorf("lit parse: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}
