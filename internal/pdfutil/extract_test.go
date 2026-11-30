package pdfutil_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"actual_helper/internal/pdfutil"
)

func TestExtractText_DecryptFailure(t *testing.T) {
	_, err := pdfutil.ExtractText(context.Background(), []byte("not a pdf"), "secret", pdfutil.ExtractionMethodDigital)
	if !errors.Is(err, pdfutil.ErrDecrypt) {
		t.Fatalf("err = %v, want ErrDecrypt", err)
	}
}

func TestExtractText_ContextTimeout(t *testing.T) {
	fakePDF := []byte("%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\n%%EOF")

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
	defer cancel()
	time.Sleep(1 * time.Millisecond)

	_, err := pdfutil.ExtractText(ctx, fakePDF, "", pdfutil.ExtractionMethodDigital)
	if err == nil {
		t.Fatal("expected error from expired context")
	}
}
