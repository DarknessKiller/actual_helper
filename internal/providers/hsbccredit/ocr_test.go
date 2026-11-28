package hsbccredit_test

import (
	"context"
	"os"
	"os/exec"

	"actual_helper/internal/pdfutil"
	hsbccreditprov "actual_helper/internal/providers/hsbccredit"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("OCR pipeline", func() {
	// The fixture is a PDF holding only a synthetic scanned image, so this spec
	// exercises LiteParse with the OCRia-nano-1 backend end to end: OCR text
	// must still arrive one transaction per line for parseTransactions.
	It("parses a scanned statement through the OCR backend", func() {
		if _, err := exec.LookPath("lit"); err != nil {
			Skip("lit not installed")
		}

		data, err := os.ReadFile("../../pdfutil/testdata/scan_statement.pdf")
		Expect(err).NotTo(HaveOccurred())

		text, err := pdfutil.ExtractText(context.Background(), data, "", pdfutil.ExtractionMethodOCR)
		Expect(err).NotTo(HaveOccurred())

		provider := hsbccreditprov.New(nil, nil, nil, nil)
		reports, err := provider.ParsePDFText(context.Background(), text)
		Expect(err).NotTo(HaveOccurred())
		Expect(reports).To(HaveLen(2))
		Expect(reports[0].Amount).To(Equal("259.00"))
		Expect(reports[0].Date).To(Equal("2026-05-17"))
		Expect(reports[0].Notes).To(Equal("PAYMENT - RECEIVED"))
		Expect(reports[1].Amount).To(Equal("-8.00"))
		Expect(reports[1].Date).To(Equal("2026-05-05"))
		Expect(reports[1].Notes).To(Equal("AP Online Retail"))
	})
})
