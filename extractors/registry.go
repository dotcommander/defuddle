package extractors

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/PuerkitoBio/goquery"
)

// ExtractorConstructor represents a function that creates an extractor
// TypeScript original code:
//
//	type ExtractorConstructor = new (document: Document, url: string, schemaOrgData?: any) => BaseExtractor;
type ExtractorConstructor func(document *goquery.Document, url string, schemaOrgData any) BaseExtractor

// ExtractorMapping represents the mapping configuration for an extractor
// TypeScript original code:
//
//	interface ExtractorMapping {
//	  patterns: (string | RegExp)[];
//	  extractor: ExtractorConstructor;
//	}
type ExtractorMapping struct {
	Patterns  []any // Can be string or *regexp.Regexp
	Extractor ExtractorConstructor
}

// Registry manages site-specific extractors with a clean, extensible API
// TypeScript original code:
//
//	export class ExtractorRegistry {
//	  private static mappings: ExtractorMapping[] = [];
//	  private static domainCache: Map<string, ExtractorConstructor | null> = new Map();
//	}
type Registry struct {
	mu       sync.RWMutex
	mappings []ExtractorMapping
	catchall []ExtractorMapping
}

// NewRegistry creates a new extractor registry
// TypeScript original code:
//
//	constructor() { this.initialize(); }
func NewRegistry() *Registry {
	registry := &Registry{
		mappings: make([]ExtractorMapping, 0),
		catchall: make([]ExtractorMapping, 0),
	}
	return registry
}

// Register adds a new extractor mapping to the registry
// TypeScript original code:
//
//	static register(mapping: ExtractorMapping) {
//	  this.mappings.push(mapping);
//	}
func (r *Registry) Register(mapping ExtractorMapping) *Registry {
	r.mu.Lock()
	defer r.mu.Unlock()
	mapping.Patterns = clonePatterns(mapping.Patterns)
	r.mappings = append(r.mappings, mapping)
	return r // Enable method chaining
}

// registerCatchallMapping appends a DOM-gated catchall mapping evaluated after
// all explicit and user-registered mappings.
func (r *Registry) registerCatchallMapping(mapping ExtractorMapping) *Registry {
	r.mu.Lock()
	defer r.mu.Unlock()
	mapping.Patterns = clonePatterns(mapping.Patterns)
	r.catchall = append(r.catchall, mapping)
	return r
}

// FindExtractor finds the appropriate extractor for the given URL
// TypeScript original code:
//
//	static findExtractor(document: Document, url: string, schemaOrgData?: any): BaseExtractor | null {
//	  try {
//	    const domain = new URL(url).hostname;
//
//	    // Check cache first
//	    if (this.domainCache.has(domain)) {
//	      const cachedExtractor = this.domainCache.get(domain);
//	      return cachedExtractor ? new cachedExtractor(document, url, schemaOrgData) : null;
//	    }
//
//	    // Find matching extractor
//	    for (const { patterns, extractor } of this.mappings) {
//	      const matches = patterns.some(pattern => {
//	        if (pattern instanceof RegExp) {
//	          return pattern.test(url);
//	        }
//	        return domain.includes(pattern);
//	      });
//
//	      if (matches) {
//	        // Cache the result
//	        this.domainCache.set(domain, extractor);
//	        return new extractor(document, url, schemaOrgData);
//	      }
//	    }
//
//	    // Cache the negative result
//	    this.domainCache.set(domain, null);
//	    return null;
//	  } catch (error) {
//	    console.error('Error in findExtractor:', error);
//	    return null;
//	  }
//	}
func (r *Registry) FindExtractor(document *goquery.Document, urlStr string, schemaOrgData any) BaseExtractor {
	if urlStr == "" {
		return nil
	}

	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil
	}

	domain := strings.ToLower(parsedURL.Hostname())
	if parsedURL.Scheme == "" || domain == "" {
		return nil
	}

	// Constructors may reject a document by returning nil. Reevaluate every
	// mapping on each lookup; URL-only state cannot represent DOM eligibility.
	for _, mapping := range r.mappingSnapshot() {
		if mapping.Extractor != nil && r.matchesPatterns(urlStr, domain, mapping.Patterns) {
			if extractor := mapping.Extractor(document, urlStr, schemaOrgData); extractor != nil {
				return extractor
			}
		}
	}

	return nil
}

// matchesPatterns checks if the URL matches any of the patterns.
// String patterns match the host exactly or as a parent domain (subdomain match):
// pattern "reddit.com" matches "reddit.com" and "old.reddit.com" but not
// "notreddit.com" or "reddit.com.evil.example". Regex patterns match the full URL.
func (r *Registry) matchesPatterns(urlStr, domain string, patterns []any) bool {
	domain = strings.ToLower(domain)
	for _, pattern := range patterns {
		switch p := pattern.(type) {
		case string:
			p = strings.ToLower(p)
			// Exact host or proper subdomain match. The "."+p guard prevents
			// deceptive suffixes like "notreddit.com" from matching "reddit.com".
			if domain == p || strings.HasSuffix(domain, "."+p) {
				return true
			}
		case *regexp.Regexp:
			// Regex pattern matching
			if p != nil && p.MatchString(urlStr) {
				return true
			}
		}
	}
	return false
}

// ClearCache is retained for API compatibility. Lookups no longer cache URLs,
// so this method is a no-op and still returns the registry for chaining.
func (r *Registry) ClearCache() *Registry {
	return r // Enable method chaining
}

// MatchesURL checks if a URL matches any pattern in the given mapping.
func (r *Registry) MatchesURL(urlStr string, mapping ExtractorMapping) bool {
	parsedURL, err := url.Parse(urlStr)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Hostname() == "" {
		return false
	}
	return r.matchesPatterns(urlStr, strings.ToLower(parsedURL.Hostname()), mapping.Patterns)
}

// clonePatterns detaches every supported mutable value at registry boundaries.
func clonePatterns(patterns []any) []any {
	cloned := slices.Clone(patterns)
	for i, pattern := range cloned {
		if expression, ok := pattern.(*regexp.Regexp); ok && expression != nil {
			cloned[i] = expression.Copy() //nolint:staticcheck // Detach mutable regexp configuration, including Longest.
		}
	}
	return cloned
}

// mappingSnapshot shares immutable registry-owned patterns with internal readers.
// Constructors run after releasing the lock and may register other mappings.
func (r *Registry) mappingSnapshot() []ExtractorMapping {
	r.mu.RLock()
	defer r.mu.RUnlock()
	mappings := make([]ExtractorMapping, 0, len(r.mappings)+len(r.catchall))
	mappings = append(mappings, r.mappings...)
	mappings = append(mappings, r.catchall...)
	return mappings
}

// GetMappings returns independent mappings, pattern slices, and regular
// expressions for introspection and caller configuration.
func (r *Registry) GetMappings() []ExtractorMapping {
	mappings := r.mappingSnapshot()
	for i := range mappings {
		mappings[i].Patterns = clonePatterns(mappings[i].Patterns)
	}
	return mappings
}

// Global registry instance and convenience functions
// TypeScript original code initializes extractors automatically

var (
	// DefaultRegistry is the global registry instance that can be extended by users
	DefaultRegistry = NewRegistry()

	// InitializeBuiltins initializes all built-in extractors
	// TypeScript original code:
	//
	//	ExtractorRegistry.initialize();
	InitializeBuiltins = sync.OnceFunc(func() {
		DefaultRegistry.initializeBuiltins()
	})
)

// initializeBuiltins registers all built-in extractors in category order.
// Registration order matters — first match wins, so catchall goes last.
func (r *Registry) initializeBuiltins() {
	registerSocial(r)
	registerNews(r)
	registerTech(r)
	registerConversation(r)
	registerCatchall(r) // MUST be last — contains DOM-gated Mastodon/Discourse
}

// Convenience functions for working with the default registry

// Register adds a mapping to the default registry
// TypeScript original code: ExtractorRegistry.register (static method)
func Register(mapping ExtractorMapping) {
	InitializeBuiltins() // Ensure built-ins are initialized
	DefaultRegistry.Register(mapping)
}

// FindExtractor finds an extractor using the default registry
// TypeScript original code: ExtractorRegistry.findExtractor (static method)
func FindExtractor(document *goquery.Document, url string, schemaOrgData any) BaseExtractor {
	InitializeBuiltins() // Ensure built-ins are initialized
	return DefaultRegistry.FindExtractor(document, url, schemaOrgData)
}

// ClearCache is a compatibility no-op on the default registry.
func ClearCache() {
	DefaultRegistry.ClearCache()
}
