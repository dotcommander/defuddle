package extractors

import (
	"regexp"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestDoc(t *testing.T, html string) *goquery.Document {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)
	return doc
}

type testExtractor struct {
	name string
}

func (e testExtractor) CanExtract() bool          { return true }
func (e testExtractor) Extract() *ExtractorResult { return &ExtractorResult{} }
func (e testExtractor) Name() string              { return e.name }

func TestNewRegistry(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	require.NotNil(t, r)
	assert.Empty(t, r.GetMappings())
}

func TestRegistry_Register(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	noop := func(_ *goquery.Document, _ string, _ any) BaseExtractor { return nil }
	mapping := ExtractorMapping{
		Patterns:  []any{"example.com"},
		Extractor: noop,
	}

	result := r.Register(mapping)

	// Returns self for chaining.
	assert.Same(t, r, result)
	assert.Len(t, r.GetMappings(), 1)
}

func TestRegistry_Register_MultipleChained(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	noop := func(_ *goquery.Document, _ string, _ any) BaseExtractor { return nil }

	r.Register(ExtractorMapping{Patterns: []any{"a.com"}, Extractor: noop}).
		Register(ExtractorMapping{Patterns: []any{"b.com"}, Extractor: noop})

	assert.Len(t, r.GetMappings(), 2)
}

func TestRegistry_FindExtractor_ByDomainString(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	called := false
	r.Register(ExtractorMapping{
		Patterns: []any{"example.com"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			called = true
			return nil
		},
	})

	doc := newTestDoc(t, "<html><body></body></html>")
	r.FindExtractor(doc, "https://example.com/page", nil)

	assert.True(t, called, "extractor constructor should be called for matching domain")
}

func TestRegistry_FindExtractor_BySubdomain(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	called := false
	r.Register(ExtractorMapping{
		Patterns: []any{"example.com"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			called = true
			return nil
		},
	})

	doc := newTestDoc(t, "<html><body></body></html>")
	r.FindExtractor(doc, "https://www.example.com/page", nil)

	assert.True(t, called, "extractor constructor should match subdomains")
}

func TestRegistry_FindExtractor_ByRegex(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	called := false
	re := regexp.MustCompile(`reddit\.com/r/.*/comments/.*`)
	r.Register(ExtractorMapping{
		Patterns: []any{re},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			called = true
			return nil
		},
	})

	doc := newTestDoc(t, "<html><body></body></html>")
	r.FindExtractor(doc, "https://reddit.com/r/golang/comments/abc123/title", nil)

	assert.True(t, called, "extractor constructor should be called for matching regex")
}

func TestRegistry_FindExtractor_DomainMatching(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		pattern   string
		url       string
		wantMatch bool
	}{
		// Exact host
		{"exact host", "reddit.com", "https://reddit.com/r/golang", true},
		{"exact host with path", "github.com", "https://github.com/owner/repo", true},

		// Legitimate subdomains
		{"www subdomain", "reddit.com", "https://www.reddit.com/r/golang", true},
		{"old subdomain", "reddit.com", "https://old.reddit.com/r/golang", true},
		{"deep subdomain", "github.com", "https://api.gist.github.com/x", true},

		// Deceptive suffixes (must NOT match — these were the leak in the old Contains fallback)
		{"deceptive prefix not-", "reddit.com", "https://notreddit.com/page", false},
		{"deceptive prefix fake-", "github.com", "https://fakegithub.com/page", false},
		{"pattern as substring inside host", "reddit.com", "https://evil.com/reddit.com/x", false},
		{"pattern as parent suffix only", "reddit.com", "https://reddit.com.evil.example/page", false},
		{"unrelated domain", "github.com", "https://gitlab.com/owner/repo", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := NewRegistry()
			called := false
			r.Register(ExtractorMapping{
				Patterns: []any{tc.pattern},
				Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
					called = true
					return nil
				},
			})

			doc := newTestDoc(t, "<html><body></body></html>")
			r.FindExtractor(doc, tc.url, nil)

			assert.Equal(t, tc.wantMatch, called,
				"pattern %q vs url %q: want match=%v", tc.pattern, tc.url, tc.wantMatch)
		})
	}
}

func TestRegistry_FindExtractor_NilForUnknown(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	noop := func(_ *goquery.Document, _ string, _ any) BaseExtractor { return nil }
	r.Register(ExtractorMapping{
		Patterns:  []any{"example.com"},
		Extractor: noop,
	})

	doc := newTestDoc(t, "<html><body></body></html>")
	extractor := r.FindExtractor(doc, "https://unknown-site.org/page", nil)

	assert.Nil(t, extractor)
}

func TestRegistry_FindExtractor_EmptyURLReturnsNil(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	doc := newTestDoc(t, "<html><body></body></html>")
	extractor := r.FindExtractor(doc, "", nil)

	assert.Nil(t, extractor)
}

func TestRegistry_ConstructsOnEveryLookup(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	callCount := 0
	r.Register(ExtractorMapping{
		Patterns: []any{"cached.com"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			callCount++
			return nil
		},
	})

	doc := newTestDoc(t, "<html><body></body></html>")

	// Every lookup traverses mappings.
	r.FindExtractor(doc, "https://cached.com/page", nil)
	assert.Equal(t, 1, callCount)

	// Second lookup constructs against the current document again.
	r.FindExtractor(doc, "https://cached.com/page", nil)
	assert.Equal(t, 2, callCount, "constructor is called on each lookup")
}

func TestRegistry_PathSpecificLookupsIndependent(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	calls := 0
	r.Register(ExtractorMapping{
		Patterns: []any{regexp.MustCompile(`news\.ycombinator\.com/item\?id=.*`)},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			calls++
			return testExtractor{name: "HackerNewsExtractor"}
		},
	})

	doc := newTestDoc(t, "<html><body></body></html>")

	assert.Nil(t, r.FindExtractor(doc, "https://news.ycombinator.com/news", nil))

	ext := r.FindExtractor(doc, "https://news.ycombinator.com/item?id=123", nil)
	require.NotNil(t, ext)
	assert.Equal(t, "HackerNewsExtractor", ext.Name())
	assert.Equal(t, 1, calls)

	assert.Nil(t, r.FindExtractor(doc, "https://news.ycombinator.com/front", nil))
	assert.Equal(t, 1, calls, "non-matching paths on the same host must not reuse a prior matching constructor")
}

func TestRegistry_RegistrationAfterMiss(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	doc := newTestDoc(t, "<html><body></body></html>")
	const targetURL = "https://late.example.com/page"

	assert.Nil(t, r.FindExtractor(doc, targetURL, nil))

	r.Register(ExtractorMapping{
		Patterns: []any{"late.example.com"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			return testExtractor{name: "LateExtractor"}
		},
	})

	ext := r.FindExtractor(doc, targetURL, nil)
	require.NotNil(t, ext)
	assert.Equal(t, "LateExtractor", ext.Name())
}

func TestRegistry_ClearCache(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	noop := func(_ *goquery.Document, _ string, _ any) BaseExtractor { return nil }
	r.Register(ExtractorMapping{
		Patterns:  []any{"clearcache.com"},
		Extractor: noop,
	})

	doc := newTestDoc(t, "<html><body></body></html>")
	r.FindExtractor(doc, "https://clearcache.com/page", nil)

	result := r.ClearCache()

	// Returns self for chaining.
	assert.Same(t, r, result)

	// The compatibility no-op preserves lookup behavior.
	_ = r.FindExtractor(doc, "https://clearcache.com/page", nil)
}

func TestRegistry_ClearCacheAfterMiss(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	doc := newTestDoc(t, "<html><body></body></html>")

	// Look up an unknown domain.
	r.FindExtractor(doc, "https://nobody.com/page", nil)

	// The compatibility no-op must not panic.
	r.ClearCache()
}

func TestRegistry_GetMappingsDeepCopiesPatterns(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	r.Register(ExtractorMapping{
		Patterns:  []any{"example.com"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor { return nil },
	})

	mappings := r.GetMappings()
	require.Len(t, mappings, 1)
	require.Len(t, mappings[0].Patterns, 1)
	mappings[0].Patterns[0] = "mutated.example.com"

	next := r.GetMappings()
	require.Len(t, next, 1)
	require.Len(t, next[0].Patterns, 1)
	assert.Equal(t, "example.com", next[0].Patterns[0])
}

func TestRegistry_MatchesURLRequiresAbsoluteURL(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	catchall := ExtractorMapping{Patterns: []any{regexp.MustCompile(`.*`)}}

	for _, urlStr := range []string{"", "example.com/path", "/relative/path", ":bad-url"} {
		t.Run(urlStr, func(t *testing.T) {
			t.Parallel()
			assert.False(t, r.MatchesURL(urlStr, catchall))
		})
	}
}

func TestRegistry_FindExtractorSkipsNilConstructors(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	r.Register(ExtractorMapping{
		Patterns:  []any{"example.com"},
		Extractor: nil,
	})
	r.Register(ExtractorMapping{
		Patterns: []any{"example.com"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			return testExtractor{name: "FallbackExtractor"}
		},
	})

	doc := newTestDoc(t, "<html><body></body></html>")
	ext := r.FindExtractor(doc, "https://example.com/page", nil)
	require.NotNil(t, ext)
	assert.Equal(t, "FallbackExtractor", ext.Name())
}

func TestInitializeBuiltins_RegistersBuiltinExtractors(t *testing.T) {
	t.Parallel()

	// Use a fresh registry to avoid coupling to the sync.Once global state.
	r := NewRegistry()
	r.initializeBuiltins()

	mappings := r.GetMappings()
	assert.Len(t, mappings, 23, "should include the pkg.go.dev built-in mapping")
}

func TestInitializeBuiltins_EachExtractorRoutes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		url  string
	}{
		{"Twitter", "https://twitter.com/user/status/123"},
		{"YouTube", "https://youtube.com/watch?v=abc123"},
		{"Reddit", "https://reddit.com/r/golang/comments/abc123/title"},
		{"HackerNews", "https://news.ycombinator.com/item?id=12345"},
		{"ChatGPT", "https://chatgpt.com/c/abc-123"},
		{"Claude", "https://claude.ai/chat/abc-123"},
		{"Grok", "https://grok.x.ai/chat"},
		{"Gemini", "https://gemini.google.com/app/abc123"},
		{"GitHub", "https://github.com/owner/repo/issues/1"},
		{"Substack", "https://newsletter.substack.com/p/some-post"},
	}

	r := NewRegistry()
	r.initializeBuiltins()

	doc := newTestDoc(t, "<html><body></body></html>")

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			extractor := r.FindExtractor(doc, tc.url, nil)
			assert.NotNil(t, extractor, "expected extractor for %s URL %s", tc.name, tc.url)
		})
	}
}

func TestInitializeBuiltins_YouTubeTranscriptPrecedesWatchExtractor(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	r.initializeBuiltins()
	doc := newTestDoc(t, `<transcript><text start="0">First cue</text></transcript>`)

	ext := r.FindExtractor(doc, "https://www.youtube.com/api/timedtext?v=abc123&lang=en", nil)
	require.NotNil(t, ext)
	assert.Equal(t, "YouTubeTranscriptExtractor", ext.Name())
}

func TestInitializeBuiltins_NewExtractorPatterns(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	r.initializeBuiltins()

	// Wikipedia: constructor always returns an extractor (CanExtract gates elsewhere).
	t.Run("Wikipedia en", func(t *testing.T) {
		t.Parallel()
		doc := newTestDoc(t, `<html><body><div id="mw-content-text"></div></body></html>`)
		ext := r.FindExtractor(doc, "https://en.wikipedia.org/wiki/Go_(programming_language)", nil)
		assert.NotNil(t, ext)
		assert.Equal(t, "WikipediaExtractor", ext.Name())
	})

	t.Run("Wikipedia de subdomain", func(t *testing.T) {
		t.Parallel()
		doc := newTestDoc(t, `<html><body><div id="mw-content-text"></div></body></html>`)
		ext := r.FindExtractor(doc, "https://de.wikipedia.org/wiki/Go", nil)
		assert.NotNil(t, ext)
	})

	t.Run("Medium custom domain CanExtract gates", func(t *testing.T) {
		t.Parallel()
		// No Medium signals in the DOM → CanExtract false → registry returns nil.
		doc := newTestDoc(t, `<html><body><article><p>text</p></article></body></html>`)
		ext := r.FindExtractor(doc, "https://medium.com/p/abc123", nil)
		assert.Nil(t, ext)
	})

	t.Run("NYTimes routes to NytimesExtractor", func(t *testing.T) {
		t.Parallel()
		doc := newTestDoc(t, "<html><body></body></html>")
		ext := r.FindExtractor(doc, "https://www.nytimes.com/2026/04/22/tech/article.html", nil)
		// NYTimes constructor always returns an extractor; CanExtract gates on JSON.
		assert.NotNil(t, ext)
		assert.Equal(t, "NytimesExtractor", ext.Name())
	})
}

func TestRegistry_NilResultFallsThroughAndReevaluatesDocument(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	r.Register(ExtractorMapping{
		Patterns: []any{"example.com"},
		Extractor: func(doc *goquery.Document, _ string, _ any) BaseExtractor {
			if doc.Find(".eligible").Length() == 0 {
				return nil
			}
			return testExtractor{name: "First"}
		},
	})
	r.Register(ExtractorMapping{
		Patterns: []any{"example.com"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			return testExtractor{name: "Fallback"}
		},
	})
	for _, tc := range []struct{ body, want string }{
		{"<p>ordinary</p>", "Fallback"},
		{`<p class="eligible">selected</p>`, "First"},
		{"<p>ordinary again</p>", "Fallback"},
	} {
		ext := r.FindExtractor(newTestDoc(t, tc.body), "https://example.com/same", nil)
		require.NotNil(t, ext)
		assert.Equal(t, tc.want, ext.Name())
	}
}

func TestInitializeBuiltins_NegativeSpoofedAndEmbeddedURLs(t *testing.T) {
	t.Parallel()

	r := NewRegistry()
	r.initializeBuiltins()
	doc := newTestDoc(t, "<html><body><p>Plain content</p></body></html>")

	cases := []struct {
		name string
		url  string
	}{
		{"embedded c2.com path", "https://blog.example.com/notes/c2.com/wiki/history"},
		{"embedded wikipedia path", "https://blog.example.com/why-en.wikipedia.org-matters"},
		{"wikipedia suffix spoof", "https://en.wikipedia.org.evil.example/wiki/Go"},
		{"embedded hackernews path", "https://archive.example/news.ycombinator.com/item?id=123"},
		{"embedded substack path", "https://blog.example.com/migrating-from-.substack.com"},
		{"embedded x.com article path", "https://blog.example.com/x.com/user/article/1"},
		{"embedded youtu.be path", "https://blog.example.com/youtu.be/abc123"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ext := r.FindExtractor(doc, tc.url, nil)
			assert.Nil(t, ext, "expected nil extractor for %s", tc.url)
		})
	}
}

func TestNewBuiltinRegistry_IsolatedAndOrderedBeforeCatchall(t *testing.T) {
	t.Parallel()

	r := NewBuiltinRegistry()
	r.Register(ExtractorMapping{
		Domains: []string{"forum.custom.example"},
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			return testExtractor{name: "CustomForumExtractor"}
		},
	})

	// Even on a Discourse-shaped DOM, the custom mapping wins over the DOM-gated catchall.
	discourseDOM := newTestDoc(t, `<html><head><meta name="generator" content="Discourse 3.0"></head><body><div class="topic-body"><p>Hello</p></div></body></html>`)
	ext := r.FindExtractor(discourseDOM, "https://forum.custom.example/t/topic/1", nil)
	require.NotNil(t, ext)
	assert.Equal(t, "CustomForumExtractor", ext.Name())

	// Built-in extractors still work on the same registry.
	plainDoc := newTestDoc(t, "<html><body></body></html>")
	assert.NotNil(t, r.FindExtractor(plainDoc, "https://github.com/owner/repo/issues/1", nil))

	// Global DefaultRegistry was not mutated by r.Register.
	assert.Nil(t, FindExtractor(plainDoc, "https://forum.custom.example/t/topic/1", nil))
}

func TestRegistry_TypedDomainsAndURLPatterns(t *testing.T) {
	t.Parallel()

	re := regexp.MustCompile(`^https://docs\.example\.org/v\d+/`)
	domains := []string{"blog.example.org"}
	urlPatterns := []*regexp.Regexp{re}

	r := NewRegistry()
	r.Register(ExtractorMapping{
		Domains:     domains,
		URLPatterns: urlPatterns,
		Extractor: func(_ *goquery.Document, _ string, _ any) BaseExtractor {
			return testExtractor{name: "TypedExtractor"}
		},
	})

	// Mutating caller slices after Register must not affect the registry.
	domains[0] = "mutated.example.org"
	urlPatterns[0] = regexp.MustCompile(`^https://mutated\.example\.org/`)

	doc := newTestDoc(t, "<html><body></body></html>")
	assert.NotNil(t, r.FindExtractor(doc, "https://blog.example.org/post", nil))
	assert.NotNil(t, r.FindExtractor(doc, "https://sub.blog.example.org/post", nil))
	assert.Nil(t, r.FindExtractor(doc, "https://notblog.example.org/post", nil))
	assert.NotNil(t, r.FindExtractor(doc, "https://docs.example.org/v2/guide", nil))
	assert.Nil(t, r.FindExtractor(doc, "https://docs.example.org/latest/guide", nil))
	assert.Nil(t, r.FindExtractor(doc, "https://mutated.example.org/post", nil))

	// GetMappings also returns detached copies of Domains and URLPatterns.
	mappings := r.GetMappings()
	require.Len(t, mappings, 1)
	mappings[0].Domains[0] = "other.example.org"
	mappings[0].URLPatterns[0] = nil

	fresh := r.GetMappings()
	assert.Equal(t, []string{"blog.example.org"}, fresh[0].Domains)
	require.Len(t, fresh[0].URLPatterns, 1)
	assert.Equal(t, re.String(), fresh[0].URLPatterns[0].String())
}
