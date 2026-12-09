package extractors

import (
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// PkgGoDevExtractor selects package documentation or a declaration identified by
// a pkg.go.dev URL fragment. Unknown fragments decline extraction so the normal
// pipeline remains available. Package URLs without fragments retain all docs.
type PkgGoDevExtractor struct {
	*ExtractorBase
}

// NewPkgGoDevExtractor creates a pkg.go.dev documentation extractor.
func NewPkgGoDevExtractor(document *goquery.Document, rawURL string, schemaOrgData any) *PkgGoDevExtractor {
	return &PkgGoDevExtractor{NewExtractorBase(document, rawURL, schemaOrgData)}
}

// Name returns the extractor identifier.
func (e *PkgGoDevExtractor) Name() string { return "PkgGoDevExtractor" }

// CanExtract confirms both the host and pkgsite's documentation DOM signature.
func (e *PkgGoDevExtractor) CanExtract() bool {
	parsed, err := url.Parse(e.url)
	return err == nil && strings.EqualFold(parsed.Hostname(), "pkg.go.dev") &&
		e.document.Find(".Documentation-content").Length() > 0 &&
		e.content(parsed.Fragment).Length() > 0
}

func (e *PkgGoDevExtractor) content(fragment string) *goquery.Selection {
	docs := e.document.Find(".Documentation-content").First()
	if fragment == "" {
		return docs
	}
	// Compare IDs directly, since Go symbols contain dots and a fragment may
	// contain characters with special meaning in a CSS selector.
	target := docs.Find("[id]").FilterFunction(func(_ int, s *goquery.Selection) bool {
		return s.AttrOr("id", "") == fragment
	}).First()
	if target.Is(".Documentation-exampleDetails") {
		return target
	}
	if target.Is("[data-kind]") {
		if target.Is(`[data-kind="constant"], [data-kind="variable"]`) {
			// Constants can share an iota expression and documentation. Keep
			// their declaration group and its prose through the next group.
			declaration := target.Closest(".Documentation-declaration")
			wrapper, _ := goquery.NewDocumentFromReader(strings.NewReader("<div></div>"))
			return wrapper.Find("div").AppendSelection(declaration.Clone()).AppendSelection(declaration.NextUntil(".Documentation-declaration").Clone())
		}
		return target.Closest(".Documentation-function, .Documentation-type, .Documentation-typeMethod, .Documentation-typeFunc")
	}
	return target.Slice(0, 0)
}

// Extract preserves declaration whitespace and associated examples. A type
// fragment selects the type's own documentation and examples, excluding the
// nested constructor and method documentation that pkgsite puts inside it.
func (e *PkgGoDevExtractor) Extract() *ExtractorResult {
	parsed, err := url.Parse(e.url)
	if err != nil || !strings.EqualFold(parsed.Hostname(), "pkg.go.dev") {
		return nil
	}
	selected := e.content(parsed.Fragment)
	if selected.Length() == 0 {
		return nil
	}
	content := selected.Clone()
	if parsed.Fragment != "" {
		content.Find(".Documentation-typeMethod, .Documentation-typeFunc").Remove()
	}
	content.Find("script, style, button, nav, [role=navigation], .Documentation-index, .Documentation-examples, .Documentation-idLink, .Documentation-exampleButtonsContainer").Remove()
	// pkgsite emits plain pre elements. Explicit Go code elements preserve the
	// language and exact declaration/example whitespace through Markdown output.
	content.Find(".Documentation-declaration pre, pre.Documentation-exampleCode").Each(func(_ int, pre *goquery.Selection) {
		code := pre.Text()
		pre.SetHtml("<code class=\"language-go\"></code>")
		pre.Find("code").SetText(code)
	})
	contentHTML, err := goquery.OuterHtml(content)
	if err != nil {
		return nil
	}
	packagePath := strings.TrimSpace(e.document.Find(".go-Main-headerTitle [data-to-copy]").First().AttrOr("data-to-copy", ""))
	if packagePath == "" {
		packagePath = strings.TrimPrefix(parsed.Path, "/")
		if before, after, ok := strings.Cut(packagePath, "@"); ok {
			_, subdir, _ := strings.Cut(after, "/")
			packagePath = strings.TrimSuffix(before+"/"+subdir, "/")
		}
	}
	version := strings.TrimPrefix(e.document.Find(`[data-test-id="UnitHeader-version"] a`).First().AttrOr("aria-label", ""), "Version: ")
	if version == "" {
		_, after, ok := strings.Cut(parsed.Path, "@")
		if ok {
			version, _, _ = strings.Cut(after, "/")
		}
	}
	title := packagePath
	if parsed.Fragment != "" {
		title += "." + parsed.Fragment
	}
	return &ExtractorResult{
		Content: contentHTML, ContentHTML: contentHTML,
		Variables: map[string]string{
			"site": "pkg.go.dev", "title": title,
			"packagePath": packagePath, "version": version, "symbol": parsed.Fragment,
		},
	}
}
