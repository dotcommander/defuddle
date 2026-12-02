package extractors

import (
	"regexp"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegistryRegistrationOwnsPatterns(t *testing.T) {
	t.Parallel()
	for name, register := range map[string]func(*Registry, ExtractorMapping) *Registry{
		"explicit": (*Registry).Register,
		"catchall": (*Registry).registerCatchallMapping,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := NewRegistry()
			patterns := []any{"example.com"}
			register(r, ExtractorMapping{
				Patterns: patterns,
				Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
					return testExtractor{name: "original"}
				},
			})
			patterns[0] = "changed.example"
			doc := newTestDoc(t, "<body></body>")
			require.NotNil(t, r.FindExtractor(doc, "https://example.com/article", nil))
			assert.Nil(t, r.FindExtractor(doc, "https://changed.example/article", nil))

			// Callers may reuse their slice while registry readers take snapshots.
			done := make(chan struct{})
			go func() {
				// Exit after a bounded number of caller-owned mutations.
				for i := range 1000 {
					patterns[0] = i
				}
				close(done)
			}()
			for range 1000 {
				r.GetMappings()
				r.FindExtractor(doc, "https://example.com/article", nil)
			}
			<-done
			assert.Equal(t, "example.com", r.GetMappings()[0].Patterns[0])
		})
	}
}

func TestRegistryOwnsRegexConfiguration(t *testing.T) {
	t.Parallel()
	for name, register := range map[string]func(*Registry, ExtractorMapping) *Registry{
		"explicit": (*Registry).Register,
		"catchall": (*Registry).registerCatchallMapping,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := NewRegistry()
			expression := regexp.MustCompile(`^https://example\.com/`)
			register(r, ExtractorMapping{
				Patterns: []any{expression},
				Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
					return testExtractor{name: "original"}
				},
			})
			doc := newTestDoc(t, "<body></body>")
			require.NoError(t, expression.UnmarshalText([]byte(`^https://caller\.example/`)))
			require.NotNil(t, r.FindExtractor(doc, "https://example.com/article", nil))
			assert.Nil(t, r.FindExtractor(doc, "https://caller.example/article", nil))

			snapshot := r.GetMappings()
			snapshotExpression := snapshot[0].Patterns[0].(*regexp.Regexp)
			assert.NotSame(t, expression, snapshotExpression)
			require.NoError(t, snapshotExpression.UnmarshalText([]byte(`^https://snapshot\.example/`)))
			require.NotNil(t, r.FindExtractor(doc, "https://example.com/article", nil))
			assert.Nil(t, r.FindExtractor(doc, "https://snapshot.example/article", nil))
			assert.Equal(t, `^https://example\.com/`, r.GetMappings()[0].Patterns[0].(*regexp.Regexp).String())
		})
	}
}

func TestRegistryIgnoresNilRegex(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	var expression *regexp.Regexp
	mapping := ExtractorMapping{
		Patterns: []any{expression},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			return testExtractor{name: "unexpected"}
		},
	}
	r.Register(mapping)
	r.registerCatchallMapping(mapping)
	doc := newTestDoc(t, "<body></body>")
	assert.Nil(t, r.FindExtractor(doc, "https://example.com/article", nil))
	assert.False(t, r.MatchesURL("https://example.com/article", mapping))
	mappings := r.GetMappings()
	require.Len(t, mappings, 2)
	for _, stored := range mappings {
		assert.Nil(t, stored.Patterns[0])
	}
}
