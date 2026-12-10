package elements

import (
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/dotcommander/defuddle/internal/constants"
)

// TypeScript original code:
// // Create new heading of same level
// const newHeading = doc.createElement(el.tagName);
//
// // Copy allowed attributes from original heading
//
//	Array.from(el.attributes).forEach(attr => {
//	  if (ALLOWED_ATTRIBUTES.has(attr.name)) {
//	    newHeading.setAttribute(attr.name, attr.value);
//	  }
//	});
//
// // Set the clean text content
// newHeading.textContent = textContent;
// buildHeadingOpenTag builds the opening heading tag with allowed attributes copied from s.
func (p *HeadingProcessor) buildHeadingOpenTag(s *goquery.Selection, tagName string) string {
	var b strings.Builder
	b.WriteString("<")
	b.WriteString(tagName)

	if node := s.Get(0); node != nil {
		for _, attr := range node.Attr {
			if constants.IsAllowedAttribute(strings.ToLower(attr.Key)) {
				b.WriteString(" ")
				b.WriteString(attr.Key)
				b.WriteString(`="`)
				b.WriteString(strings.ReplaceAll(attr.Val, `"`, "&quot;"))
				b.WriteString(`"`)
			}
		}
	}

	b.WriteString(">")
	return b.String()
}

// replaceHeadingContent replaces heading content while preserving structure
func (p *HeadingProcessor) replaceHeadingContent(s *goquery.Selection, textContent string, _ *HeadingProcessingOptions) {
	// Escape text content
	escapedContent := strings.ReplaceAll(textContent, "&", "&amp;")
	escapedContent = strings.ReplaceAll(escapedContent, "<", "&lt;")
	escapedContent = strings.ReplaceAll(escapedContent, ">", "&gt;")
	p.replaceHeadingWithHTML(s, escapedContent)
}

// replaceHeadingWithHTML replaces heading content with cleaned inner HTML while
// preserving allowed attributes on the heading element.
func (p *HeadingProcessor) replaceHeadingWithHTML(s *goquery.Selection, innerHTML string) {
	tagName := goquery.NodeName(s)
	headingHTML := p.buildHeadingOpenTag(s, tagName) + innerHTML + "</" + tagName + ">"
	s.ReplaceWithHtml(headingHTML)
}

// ProcessHeadings processes all headings in the document (public interface)
// TypeScript original code:
//
//	export function processHeadings(doc: Document, options?: HeadingOptions): void {
//	  const processor = new HeadingProcessor(doc);
//	  processor.processAllHeadings(options || defaultOptions);
//	}
func ProcessHeadings(doc *goquery.Document, options *HeadingProcessingOptions) {
	processor := NewHeadingProcessor(doc)
	processor.ProcessHeadings(options)
}

// ProcessHeadingsInScope processes headings within the given container element.
func ProcessHeadingsInScope(scope *goquery.Selection, options *HeadingProcessingOptions) {
	processor := &HeadingProcessor{}
	if options == nil {
		options = DefaultHeadingProcessingOptions()
	}
	scope.Find("h1, h2, h3, h4, h5, h6").Each(func(_ int, s *goquery.Selection) {
		processor.processHeading(s, options)
	})
}
