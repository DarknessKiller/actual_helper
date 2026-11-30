package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"

	"actual_helper/internal/models"
	"actual_helper/internal/pdfutil"
)

// ErrUnsupportedFormat marks a provider that cannot parse the detected format,
// so the service and handler layers can answer with a client error instead of
// a 500.
var ErrUnsupportedFormat = errors.New("unsupported file format")

// UnsupportedFormat builds the sentinel-wrapped error every provider returns
// from a parser it does not support.
func UnsupportedFormat(providerName string) error {
	return fmt.Errorf("not supported for %s provider: %w", providerName, ErrUnsupportedFormat)
}

type Provider interface {
	Name() string
	ParseCSV(ctx context.Context, r io.Reader) ([]models.ActualBudgetReport, error)
	ParsePDFText(ctx context.Context, text string) ([]models.ActualBudgetReport, error)

	ExtractionMethod() pdfutil.ExtractionMethod
}

// ConfigurableProvider is an optional interface providers can implement
// to receive runtime config updates (exclude/include keywords, category rules, account mappings).
type ConfigurableProvider interface {
	Reload(excludeKeywords, includeKeywords []string, categories []models.CategoryRule, accountMappings map[string]string)
}

type Registry struct {
	providers map[string]Provider
}

func NewRegistry() *Registry {
	return &Registry{providers: make(map[string]Provider)}
}

func (registry *Registry) Register(provider Provider) {
	registry.providers[provider.Name()] = provider
}

func (registry *Registry) Get(name string) (Provider, bool) {
	provider, ok := registry.providers[name]
	return provider, ok
}

// All returns every registered provider, sorted by name for deterministic
// iteration (e.g. applying config tuning across all providers).
func (registry *Registry) All() []Provider {
	names := make([]string, 0, len(registry.providers))
	for name := range registry.providers {
		names = append(names, name)
	}
	sort.Strings(names)

	all := make([]Provider, 0, len(names))
	for _, name := range names {
		all = append(all, registry.providers[name])
	}
	return all
}
