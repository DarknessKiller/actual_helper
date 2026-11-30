package services_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"

	"actual_helper/internal/bootstrap"
	"actual_helper/internal/config"
	"actual_helper/internal/models"
	"actual_helper/internal/pdfutil"
	"actual_helper/internal/providers"
	"actual_helper/internal/services"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type mockProvider struct {
	name       string
	csvReports []models.ActualBudgetReport
	csvErr     error
	pdfReports []models.ActualBudgetReport
	pdfErr     error
}

func (m *mockProvider) Name() string { return m.name }
func (m *mockProvider) ParseCSV(_ context.Context, _ io.Reader) ([]models.ActualBudgetReport, error) {
	return m.csvReports, m.csvErr
}
func (m *mockProvider) ParsePDFText(_ context.Context, _ string) ([]models.ActualBudgetReport, error) {
	return m.pdfReports, m.pdfErr
}
func (m *mockProvider) ExtractionMethod() pdfutil.ExtractionMethod {
	return pdfutil.ExtractionMethodDigital
}

var _ = Describe("ConvertService", func() {
	var (
		svc *services.ConvertService
		reg *providers.Registry
		ctx = context.Background()
	)

	BeforeEach(func() {
		reg = providers.NewRegistry()
		svc = services.NewConvertService(reg, nil, map[string]bootstrap.ProviderFactory{})
	})

	Describe("ConvertFile", func() {
		It("returns error for unknown provider", func() {
			_, err := svc.ConvertFile(ctx, "unknown", []byte(""), "", "")
			Expect(err).To(MatchError(ContainSubstring(`provider "unknown" not found`)))
			Expect(errors.Is(err, services.ErrProviderNotFound)).To(BeTrue())
		})

		It("treats application/octet-stream as CSV when the bytes are not a PDF", func() {
			reg.Register(&mockProvider{
				name:       "test",
				csvReports: []models.ActualBudgetReport{{Account: "A", Date: "2026-01-01", Amount: "1.00"}},
			})

			_, err := svc.ConvertFile(ctx, "test", []byte("a,b,c"), "application/octet-stream", "")
			Expect(err).NotTo(HaveOccurred())
		})

		It("sniffs a PDF sent as application/octet-stream", func() {
			reg.Register(&mockProvider{
				name:       "test",
				csvReports: []models.ActualBudgetReport{{Account: "A", Date: "2026-01-01", Amount: "1.00"}},
			})

			_, err := svc.ConvertFile(ctx, "test", []byte("%PDF-1.4 not a real pdf"), "application/octet-stream", "")
			Expect(err).To(HaveOccurred())
			Expect(err).To(MatchError(ContainSubstring("pdf extraction")))
		})

		It("returns ErrUnsupportedContentType for an unknown type", func() {
			reg.Register(&mockProvider{name: "test"})

			_, err := svc.ConvertFile(ctx, "test", []byte("a,b,c"), "application/xml", "")
			Expect(errors.Is(err, services.ErrUnsupportedContentType)).To(BeTrue())
		})

		It("parses CSV and returns CSV bytes", func() {
			mock := &mockProvider{
				name: "test",
				csvReports: []models.ActualBudgetReport{
					{Account: "Current", Date: "2026-06-13", Payee: "Test", Amount: "100.00"},
				},
			}
			reg.Register(mock)

			csvBytes, err := svc.ConvertFile(ctx, "test", []byte("a,b,c"), "text/csv", "")
			Expect(err).NotTo(HaveOccurred())
			Expect(csvBytes).NotTo(BeEmpty())

			output := string(csvBytes)
			Expect(output).To(ContainSubstring("Account,Date,Payee,Notes,Category_Group,Category,Amount,Split_Amount,Cleared"))
			Expect(output).To(ContainSubstring("Current,2026-06-13,Test,,,,"))
		})

		It("routes PDF files to ParsePDFText", func() {
			mock := &mockProvider{
				name:   "test",
				pdfErr: nil,
			}
			reg.Register(mock)

			_, err := svc.ConvertFile(ctx, "test", []byte("%PDF-content"), "application/pdf", "")
			Expect(err).To(HaveOccurred())
		})

		It("returns multiple records as CSV", func() {
			mock := &mockProvider{
				name: "test",
				csvReports: []models.ActualBudgetReport{
					{Account: "A", Date: "2026-01-01", Payee: "P1", Amount: "10.00"},
					{Account: "A", Date: "2026-01-02", Payee: "P2", Amount: "-5.00"},
				},
			}
			reg.Register(mock)

			csvBytes, err := svc.ConvertFile(ctx, "test", []byte("a,b,c"), "text/csv", "")
			Expect(err).NotTo(HaveOccurred())

			lines := strings.Split(strings.TrimSpace(string(csvBytes)), "\n")
			Expect(lines).To(HaveLen(3))
			Expect(lines[1]).To(ContainSubstring("P1"))
			Expect(lines[2]).To(ContainSubstring("P2"))
		})
	})

	Describe("ToActualCSV", func() {
		It("writes CSV header", func() {
			reports := []models.ActualBudgetReport{}
			data, err := services.ToActualCSV(reports)
			Expect(err).NotTo(HaveOccurred())

			output := string(data)
			Expect(output).To(Equal("Account,Date,Payee,Notes,Category_Group,Category,Amount,Split_Amount,Cleared\n"))
		})

		It("writes all fields from reports", func() {
			reports := []models.ActualBudgetReport{
				{
					Account:       "Savings",
					Date:          "2026-06-15",
					Payee:         "Alice",
					Notes:         "Birthday gift",
					CategoryGroup: "Income",
					Category:      "Gifts",
					Amount:        "200.00",
					SplitAmount:   "",
					Cleared:       "true",
				},
			}
			data, err := services.ToActualCSV(reports)
			Expect(err).NotTo(HaveOccurred())

			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			Expect(lines[1]).To(Equal("Savings,2026-06-15,Alice,Birthday gift,Income,Gifts,200.00,,true"))
		})

		It("keeps account numbers unmasked in the output", func() {
			reports := []models.ActualBudgetReport{
				{Account: "1234 5678 9012 3456", Date: "2026-01-01", Amount: "-10.00"},
			}
			data, err := services.ToActualCSV(reports)
			Expect(err).NotTo(HaveOccurred())

			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			Expect(lines[1]).To(ContainSubstring("1234 5678 9012 3456"))
		})

		It("handles empty report list", func() {
			data, err := services.ToActualCSV([]models.ActualBudgetReport{})
			Expect(err).NotTo(HaveOccurred())
			Expect(bytes.HasSuffix(data, []byte("\n"))).To(BeTrue())
		})

		Describe("session-scoped config", func() {
			type sessionMock struct {
				mockProvider
				excludeKeywords []string
			}

			var loader *config.Loader
			var builds []*sessionMock

			// sessionFactory records every built instance so per-request isolation
			// can be observed without touching the shared registry singleton.
			sessionFactory := func() bootstrap.ProviderFactory {
				return func(excludeKeywords, _ []string, _ []models.CategoryRule, _ map[string]string) providers.Provider {
					m := &sessionMock{
						mockProvider:    mockProvider{name: "test", csvReports: []models.ActualBudgetReport{}},
						excludeKeywords: excludeKeywords,
					}
					builds = append(builds, m)
					return m
				}
			}

			BeforeEach(func() {
				loader = config.NewLoader()
				builds = nil
				Expect(loader.ApplySessionConfig("session-a", []byte(`{"providers":{"test":{"exclude_keywords":["One"]}}}`))).To(Succeed())
				Expect(loader.ApplySessionConfig("session-b", []byte(`{"providers":{"test":{"exclude_keywords":["Two"]}}}`))).To(Succeed())
				reg.Register(&mockProvider{name: "test"})
			})

			It("builds a per-session provider carrying that session's rules", func() {
				svc := services.NewConvertService(reg, loader, map[string]bootstrap.ProviderFactory{
					"test": sessionFactory(),
				})

				_, err := svc.ConvertFile(services.WithSessionID(context.Background(), "session-a"), "test", []byte("a,b,c"), "text/csv", "")
				Expect(err).NotTo(HaveOccurred())
				Expect(builds).To(HaveLen(1))
				Expect(builds[0].excludeKeywords).To(ConsistOf("One"))
			})

			It("builds a different ruleset per session id", func() {
				svc := services.NewConvertService(reg, loader, map[string]bootstrap.ProviderFactory{
					"test": sessionFactory(),
				})

				_, err := svc.ConvertFile(services.WithSessionID(context.Background(), "session-b"), "test", []byte("a,b,c"), "text/csv", "")
				Expect(err).NotTo(HaveOccurred())
				Expect(builds).To(HaveLen(1))
				Expect(builds[0].excludeKeywords).To(ConsistOf("Two"))
			})

			It("keeps the shared provider pristine when no session rules exist", func() {
				svc := services.NewConvertService(reg, loader, map[string]bootstrap.ProviderFactory{
					"test": sessionFactory(),
				})

				_, err := svc.ConvertFile(context.Background(), "test", []byte("a,b,c"), "text/csv", "")
				Expect(err).NotTo(HaveOccurred())
				Expect(builds).To(BeEmpty())
			})

			It("fails closed when a session ruleset has no registered factory", func() {
				svc := services.NewConvertService(reg, loader, map[string]bootstrap.ProviderFactory{})

				_, err := svc.ConvertFile(services.WithSessionID(context.Background(), "session-a"), "test", []byte("a,b,c"), "text/csv", "")
				Expect(err).To(MatchError(ContainSubstring("does not support session configuration")))
			})

			It("merges global and session rules", func() {
				Expect(loader.ApplyConfig([]byte(`{"global":{"exclude_keywords":["Global"]}}`))).To(Succeed())

				svc := services.NewConvertService(reg, loader, map[string]bootstrap.ProviderFactory{
					"test": sessionFactory(),
				})
				_, err := svc.ConvertFile(services.WithSessionID(context.Background(), "session-a"), "test", []byte("a,b,c"), "text/csv", "")
				Expect(err).NotTo(HaveOccurred())
				Expect(builds).To(HaveLen(1))
				Expect(builds[0].excludeKeywords).To(ConsistOf("Global", "One"))
			})
		})
	})
})
