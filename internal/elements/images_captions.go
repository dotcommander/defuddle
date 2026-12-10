package elements

import (
	stdhtml "html"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// containsImage checks if an element contains any image-related children.
func containsImage(el *goquery.Selection) bool {
	return el.Find("img, video, picture, source").Length() > 0
}

// findMainImages returns all non-placeholder <picture> and standalone <img>
// (not inside a <picture>) elements within el in document order, regardless of
// whether alt is set. Falls back to video/source if no picture or img is found.
func findMainImages(el *goquery.Selection) []*goquery.Selection {
	var images []*goquery.Selection
	containerNode := el.Get(0)

	el.Find("picture, img").Each(func(_ int, s *goquery.Selection) {
		tag := goquery.NodeName(s)
		if tag == "picture" {
			images = append(images, s)
			return
		}
		// Skip imgs inside a <picture> (the <picture> itself is collected).
		if isInsideTag(s.Get(0), containerNode, "picture") {
			return
		}
		src := strings.TrimSpace(s.AttrOr("src", ""))
		if isSVGDataURL(src) || isBase64Placeholder(src) {
			return
		}
		images = append(images, s)
	})

	if len(images) > 0 {
		return images
	}

	// Video fallback
	if vid := el.Find("video").First(); vid.Length() > 0 {
		return []*goquery.Selection{vid}
	}

	// Source fallback
	if src := el.Find("source").First(); src.Length() > 0 {
		return []*goquery.Selection{src}
	}

	// Last resort: any image element
	if mediaEl := el.Find("img, picture, source, video").First(); mediaEl.Length() > 0 {
		return []*goquery.Selection{mediaEl}
	}
	return nil
}

// isInsideTag reports whether node has an ancestor with the given tag name
// before reaching boundary (exclusive).
func isInsideTag(node, boundary *html.Node, tag string) bool {
	if node == nil {
		return false
	}
	for cur := node.Parent; cur != nil && cur != boundary; cur = cur.Parent {
		if cur.Type == html.ElementNode && cur.Data == tag {
			return true
		}
	}
	return false
}

// keepImageLink returns the HTML for img, preserving an enclosing <a href="...">
// wrapper if one exists inside container (excluding container itself).
func keepImageLink(img, container *goquery.Selection) string {
	imgHTML, err := goquery.OuterHtml(img)
	if err != nil {
		return ""
	}
	if img.Length() == 0 || container.Length() == 0 {
		return imgHTML
	}

	containerNode := container.Get(0)
	for cur := img.Get(0).Parent; cur != nil && cur != containerNode; cur = cur.Parent {
		if cur.Type == html.ElementNode && cur.Data == "a" {
			var href string
			for _, attr := range cur.Attr {
				if attr.Key == "href" {
					href = strings.TrimSpace(attr.Val)
					break
				}
			}
			if href == "" || strings.HasPrefix(strings.ToLower(href), "javascript:") {
				continue
			}
			var b strings.Builder
			b.WriteString("<a")
			for _, attr := range cur.Attr {
				b.WriteByte(' ')
				b.WriteString(attr.Key)
				b.WriteString(`="`)
				b.WriteString(stdhtml.EscapeString(attr.Val))
				b.WriteByte('"')
			}
			b.WriteByte('>')
			b.WriteString(imgHTML)
			b.WriteString("</a>")
			return b.String()
		}
	}
	return imgHTML
}

// createFigure builds a normalized <figure> HTML string containing all images
// (with preserved <a href="..."> wrappers) and an optional cleaned <figcaption>.
func createFigure(imgs []*goquery.Selection, container, caption *goquery.Selection) string {
	var b strings.Builder
	b.WriteString("<figure>")
	for _, img := range imgs {
		b.WriteString(keepImageLink(img, container))
	}
	if caption != nil && caption.Length() > 0 && hasMeaningfulCaption(caption) {
		if capHTML := buildCaptionHTML(caption); capHTML != "" {
			b.WriteString("<figcaption>")
			b.WriteString(capHTML)
			b.WriteString("</figcaption>")
		}
	}
	b.WriteString("</figure>")
	return b.String()
}

// buildCaptionHTML preserves inline caption HTML when it contains no media
// elements and no repeated long text nodes (len >= 10), falling back to safe
// deduplicated escaped text otherwise.
func buildCaptionHTML(caption *goquery.Selection) string {
	if caption == nil || caption.Length() == 0 {
		return ""
	}
	hasMedia := caption.Find("img, picture, video, figure").Length() > 0
	if !hasMedia && !hasRepeatedLongTextNodes(caption.Get(0)) {
		if inner, err := caption.Html(); err == nil && strings.TrimSpace(inner) != "" {
			return inner
		}
	}

	var parts []string
	seen := make(map[string]bool)
	collectDeduplicatedText(caption.Get(0), seen, &parts)
	return stdhtml.EscapeString(strings.Join(parts, " "))
}

// hasRepeatedLongTextNodes reports whether root contains duplicate trimmed
// text nodes of length >= 10.
func hasRepeatedLongTextNodes(root *html.Node) bool {
	seen := make(map[string]bool)
	return walkRepeatedLongText(root, seen)
}

func walkRepeatedLongText(n *html.Node, seen map[string]bool) bool {
	if n == nil {
		return false
	}
	if n.Type == html.TextNode {
		t := strings.TrimSpace(n.Data)
		if len(t) >= 10 {
			if seen[t] {
				return true
			}
			seen[t] = true
		}
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if walkRepeatedLongText(c, seen) {
			return true
		}
	}
	return false
}

func collectDeduplicatedText(n *html.Node, seen map[string]bool, parts *[]string) {
	if n == nil {
		return
	}
	if n.Type == html.ElementNode {
		switch n.Data {
		case "img", "picture", "video", "figure", "script", "style":
			return
		}
	}
	if n.Type == html.TextNode {
		t := strings.TrimSpace(n.Data)
		if t != "" && !seen[t] {
			seen[t] = true
			*parts = append(*parts, t)
		}
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectDeduplicatedText(c, seen, parts)
	}
}

// captionSelectors is the combined selector for caption-like elements.
const captionSelectors = `[class*="caption"], [class*="description"], [class*="credit"], [class*="text"], [class*="image-caption"], [class*="photo-caption"]`

// findCaption finds a caption element near an image.
func findCaption(el *goquery.Selection) *goquery.Selection {
	if fc := el.Find("figcaption").First(); fc.Length() > 0 {
		return fc
	}
	if c := captionByClass(el); c != nil {
		return c
	}
	if c := captionFromSibling(el); c != nil {
		return c
	}
	return captionFromFollowingText(el)
}

// captionByClass finds a non-media descendant matching a caption-class selector.
func captionByClass(el *goquery.Selection) *goquery.Selection {
	var found *goquery.Selection
	el.Find(captionSelectors).Each(func(_ int, capEl *goquery.Selection) {
		if found != nil {
			return
		}
		tag := goquery.NodeName(capEl)
		if tag == "img" || tag == "video" || tag == "picture" || tag == "source" {
			return
		}
		if text := strings.TrimSpace(capEl.Text()); text != "" {
			found = capEl
		}
	})
	return found
}

// captionFromSibling finds a sibling element whose class indicates a caption, credit, or description.
func captionFromSibling(el *goquery.Selection) *goquery.Selection {
	if el.Length() == 0 || el.Get(0).Parent == nil {
		return nil
	}
	var found *goquery.Selection
	el.Parent().Children().Each(func(_ int, sib *goquery.Selection) {
		if found != nil {
			return
		}
		if sib.Get(0) == el.Get(0) {
			return
		}
		class := strings.ToLower(sib.AttrOr("class", ""))
		if strings.Contains(class, "caption") || strings.Contains(class, "credit") || strings.Contains(class, "description") {
			if text := strings.TrimSpace(sib.Text()); text != "" {
				found = sib
			}
		}
	})
	return found
}

// captionFromFollowingText finds an inline text element (em/strong/span/...) following an image.
func captionFromFollowingText(el *goquery.Selection) *goquery.Selection {
	var found *goquery.Selection
	el.Find("img").Each(func(_ int, img *goquery.Selection) {
		if found != nil {
			return
		}
		// Walk next siblings of the img's parent context
		for sib := img.Get(0).NextSibling; sib != nil; sib = sib.NextSibling {
			if sib.Type != html.ElementNode {
				continue
			}
			switch sib.Data {
			case "em", "strong", "span", "i", "b", "small", "cite":
				sel := el.FindSelection(goquery.NewDocumentFromNode(sib).Selection)
				if sel.Length() == 0 {
					// Construct selection from the node directly
					sel = goquery.NewDocumentFromNode(sib).Find(sib.Data).First()
				}
				text := strings.TrimSpace(extractNodeText(sib))
				if text != "" && sel.Length() > 0 {
					found = sel
					return
				}
			}
		}
	})
	return found
}

// hasMeaningfulCaption checks if a caption element has meaningful text content.
func hasMeaningfulCaption(caption *goquery.Selection) bool {
	text := strings.TrimSpace(caption.Text())
	if len(text) < 10 {
		return false
	}
	if strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://") {
		return false
	}
	if filenamePatternRe.MatchString(text) {
		return false
	}
	if matched, _ := regexp.MatchString(`^\d+$`, text); matched {
		return false
	}
	if datePatternRe.MatchString(text) {
		return false
	}
	return true
}

// extractNodeText extracts text from an html.Node tree.
func extractNodeText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		sb.WriteString(extractNodeText(c))
	}
	return sb.String()
}
