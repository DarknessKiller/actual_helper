package handlers_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"

	"actual_helper/internal/bootstrap"
	"actual_helper/internal/handlers"
	"actual_helper/internal/models"
	"actual_helper/internal/pdfutil"
	"actual_helper/internal/providers"
	"actual_helper/internal/services"

	"github.com/go-fuego/fuego"
	"github.com/go-fuego/fuego/option"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type mockProvider struct {
	name string
}

func (m *mockProvider) Name() string { return m.name }
func (m *mockProvider) ParseCSV(context.Context, io.Reader) ([]models.ActualBudgetReport, error) {
	return []models.ActualBudgetReport{
		{Account: "Current", Date: "2026-06-13", Payee: "", Notes: "Top Up", Amount: "500.00"},
	}, nil
}
func (m *mockProvider) ParsePDFText(context.Context, string) ([]models.ActualBudgetReport, error) {
	return nil, nil
}
func (m *mockProvider) ExtractionMethod() pdfutil.ExtractionMethod {
	return pdfutil.ExtractionMethodDigital
}

type unsupportedCSVProvider struct{ mockProvider }

func (m *unsupportedCSVProvider) ParseCSV(context.Context, io.Reader) ([]models.ActualBudgetReport, error) {
	return nil, providers.UnsupportedFormat(m.name)
}

type failingProvider struct{ mockProvider }

func (m *failingProvider) ParseCSV(context.Context, io.Reader) ([]models.ActualBudgetReport, error) {
	return nil, errors.New("boom")
}

var _ = Describe("ConvertHandler", func() {
	Describe("via HTTP", func() {
		It("returns 400 when file is missing", func() {
			reg := providers.NewRegistry()
			reg.Register(&mockProvider{name: "test"})
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			c := fuego.NewServer()
			handlers.RegisterConvertRoutes(c, dummyHandler)

			req := httptest.NewRequest("POST", "/convert/test", nil)
			w := httptest.NewRecorder()
			c.Mux.ServeHTTP(w, req)

			Expect(w.Code).To(Equal(http.StatusBadRequest))
		})

		It("returns 404 for unregistered provider", func() {
			reg := providers.NewRegistry()
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="test.csv"`)
			h.Set("Content-Type", "text/csv")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			_, err = fw.Write([]byte("a,b,c"))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/unknown", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusNotFound))
		})

		It("returns 415 for an unsupported content type", func() {
			reg := providers.NewRegistry()
			reg.Register(&mockProvider{name: "test"})
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="test.xml"`)
			h.Set("Content-Type", "application/xml")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			_, err = fw.Write([]byte("<not-csv/>"))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/test", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusUnsupportedMediaType))
		})

		It("returns 413 when the file part exceeds the in-memory limit", func() {
			reg := providers.NewRegistry()
			reg.Register(&mockProvider{name: "test"})
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="test.csv"`)
			h.Set("Content-Type", "text/csv")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			_, err = fw.Write(bytes.Repeat([]byte("a"), 32*1024*1024+1))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/test", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusRequestEntityTooLarge))
		})

		It("returns 415 when the provider rejects the format", func() {
			reg := providers.NewRegistry()
			reg.Register(&unsupportedCSVProvider{mockProvider: mockProvider{name: "test"}})
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="test.csv"`)
			h.Set("Content-Type", "text/csv")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			_, err = fw.Write([]byte("a,b,c"))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/test", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusUnsupportedMediaType))
		})

		It("returns 500 when the provider fails unexpectedly", func() {
			reg := providers.NewRegistry()
			reg.Register(&failingProvider{mockProvider: mockProvider{name: "test"}})
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="test.csv"`)
			h.Set("Content-Type", "text/csv")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			_, err = fw.Write([]byte("a,b,c"))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/test", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusInternalServerError))
		})

		It("returns 400 when the PDF cannot be decrypted", func() {
			reg := providers.NewRegistry()
			reg.Register(&mockProvider{name: "test"})
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="stmt.pdf"`)
			h.Set("Content-Type", "application/pdf")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			_, err = fw.Write([]byte("not a pdf"))
			Expect(err).ToNot(HaveOccurred())
			pw, err := w.CreateFormField("password")
			Expect(err).ToNot(HaveOccurred())
			_, err = pw.Write([]byte("wrong-password"))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/test", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusBadRequest))
		})

		It("returns 413 when the multipart body exceeds the total cap", func() {
			reg := providers.NewRegistry()
			reg.Register(&mockProvider{name: "test"})
			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="test.csv"`)
			h.Set("Content-Type", "text/csv")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			// The file fits the 32 MiB part cap; the extra part pushes the
			// whole body past the total request cap.
			_, err = fw.Write(bytes.Repeat([]byte("a"), 32*1024*1024))
			Expect(err).ToNot(HaveOccurred())
			extra, err := w.CreateFormField("note")
			Expect(err).ToNot(HaveOccurred())
			_, err = extra.Write(bytes.Repeat([]byte("b"), 2*1024*1024))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/test", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusRequestEntityTooLarge))
		})

		It("returns CSV on successful conversion", func() {
			reg := providers.NewRegistry()
			reg.Register(&mockProvider{name: "test"})

			svc := services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
			dummyHandler := handlers.NewConvertHandler(svc)

			s := fuego.NewServer()
			fuego.Post(s, "/convert/{provider}", dummyHandler.Convert,
				option.Tags("convert"),
			)

			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="file"; filename="test.csv"`)
			h.Set("Content-Type", "text/csv")
			fw, err := w.CreatePart(h)
			Expect(err).ToNot(HaveOccurred())
			_, err = fw.Write([]byte("dummy,csv,data"))
			Expect(err).ToNot(HaveOccurred())
			Expect(w.Close()).To(Succeed())

			req := httptest.NewRequest("POST", "/convert/test", &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			rr := httptest.NewRecorder()
			s.Mux.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(http.StatusOK))
			Expect(rr.Header().Get("Content-Type")).To(Equal("text/csv"))
			Expect(rr.Header().Get("Content-Disposition")).To(MatchRegexp(`attachment; filename=".*\.csv"`))
			Expect(rr.Body.String()).To(ContainSubstring("Account,Date,Payee"))
			Expect(rr.Body.String()).To(ContainSubstring("Top Up"))
		})
	})
})
