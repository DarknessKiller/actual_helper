package pdfutil_test

import (
	"context"
	"os"
	"testing"

	"actual_helper/internal/pdfutil"
)

func benchExtract(b *testing.B, file string, m pdfutil.ExtractionMethod) {
	src, err := os.ReadFile(file)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		data := append([]byte(nil), src...)
		if _, err := pdfutil.ExtractText(context.Background(), data, "", m); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExtractDigital(b *testing.B) {
	benchExtract(b, "testdata/fake_statement.pdf", pdfutil.ExtractionMethodDigital)
}

func BenchmarkExtractPdftotext(b *testing.B) {
	benchExtract(b, "testdata/fake_statement.pdf", pdfutil.ExtractionMethodPdftotext)
}

func BenchmarkExtractOCR(b *testing.B) {
	benchExtract(b, "testdata/scan_statement.pdf", pdfutil.ExtractionMethodOCR)
}
