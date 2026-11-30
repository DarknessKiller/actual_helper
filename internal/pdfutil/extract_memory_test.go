package pdfutil

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("ExtractText in memory", func() {
	var fakePDF []byte
	ctx := context.Background()

	BeforeEach(func() {
		var err error
		fakePDF, err = os.ReadFile("testdata/fake_statement.pdf")
		Expect(err).NotTo(HaveOccurred())
	})

	// Copy per call: ExtractText zeroes the buffer it was given.
	copyOfFakePDF := func() []byte { return bytes.Clone(fakePDF) }

	tempDirAssertion := func() string {
		tmp := GinkgoT().TempDir()
		GinkgoT().Setenv("TMPDIR", tmp)
		return tmp
	}

	expectNoTempFiles := func(tmp string) {
		entries, err := os.ReadDir(tmp)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(BeEmpty())
	}

	It("extracts text directly from memory", func() {
		text, err := ExtractText(ctx, copyOfFakePDF(), "", ExtractionMethodDigital)
		Expect(err).NotTo(HaveOccurred())
		Expect(text).To(ContainSubstring("12345"))
	})

	It("ignores a password on an unencrypted PDF", func() {
		text, err := ExtractText(ctx, copyOfFakePDF(), "typed-by-mistake", ExtractionMethodDigital)
		Expect(err).NotTo(HaveOccurred())
		Expect(text).To(ContainSubstring("12345"))
	})

	It("writes nothing to disk in digital mode", func() {
		tmp := tempDirAssertion()

		text, err := ExtractText(ctx, copyOfFakePDF(), "", ExtractionMethodDigital)
		Expect(err).NotTo(HaveOccurred())
		Expect(text).To(ContainSubstring("12345"))

		expectNoTempFiles(tmp)
	})

	It("extracts text via pdftotext without temp files", func() {
		requireTools("pdftotext")
		tmp := tempDirAssertion()

		text, err := ExtractText(ctx, copyOfFakePDF(), "", ExtractionMethodPdftotext)
		Expect(err).NotTo(HaveOccurred())
		Expect(text).To(ContainSubstring("12345"))

		expectNoTempFiles(tmp)
	})

	It("OCRs a digital PDF with LiteParse without temp files", func() {
		requireTools("lit")
		tmp := tempDirAssertion()

		text, err := ExtractText(ctx, copyOfFakePDF(), "", ExtractionMethodOCR)
		Expect(err).NotTo(HaveOccurred())
		Expect(text).To(ContainSubstring("12345"))

		expectNoTempFiles(tmp)
	})

	It("OCRs a scanned statement into one line per transaction", func() {
		requireTools("lit")
		tmp := tempDirAssertion()

		scanned, err := os.ReadFile("testdata/scan_statement.pdf")
		Expect(err).NotTo(HaveOccurred())

		text, err := ExtractText(ctx, scanned, "", ExtractionMethodOCR)
		Expect(err).NotTo(HaveOccurred())
		Expect(text).To(ContainSubstring("Statement Date 04 Jun 2026"))
		// The rows must stay on one line each: the hsbccredit parser matches a
		// whole transaction with one regex, so column-per-line OCR would drop it.
		Expect(text).To(MatchRegexp(`(?m)^17 MAY\s+17 MAY\s+PAYMENT - RECEIVED\s+259\.00CR$`))
		Expect(text).To(MatchRegexp(`(?m)^06 MAY\s+05 MAY\s+AP Online Retail\s+8\.00$`))

		expectNoTempFiles(tmp)
	})

	It("returns an error when the lit CLI is missing", func() {
		GinkgoT().Setenv("PATH", GinkgoT().TempDir())

		_, err := ExtractText(ctx, copyOfFakePDF(), "", ExtractionMethodOCR)
		Expect(err).To(MatchError(ContainSubstring("lit parse")))
	})

	It("turns a parser panic into an error", func() {
		// Point the page object's xref entry at the file header so the library
		// panics while resolving it. Without the recover in the worker
		// goroutine the whole process would die.
		malformed := bytes.Replace(copyOfFakePDF(),
			[]byte("0000000655 00000 n"), []byte("0000000009 00000 n"), 1)

		_, err := ExtractText(ctx, malformed, "", ExtractionMethodDigital)
		Expect(err).To(MatchError(ContainSubstring("pdf parser panic")))
	})

	It("wraps an expired OCR run without losing the deadline", func() {
		requireTools("lit")
		expired, cancel := context.WithTimeout(ctx, time.Nanosecond)
		defer cancel()

		_, err := ExtractText(expired, copyOfFakePDF(), "", ExtractionMethodOCR)
		Expect(err).To(MatchError(ContainSubstring("lit parse timeout")))
		Expect(errors.Is(err, context.DeadlineExceeded)).To(BeTrue())
	})
})

func requireTools(names ...string) {
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			Skip(name + " not installed")
		}
	}
}
