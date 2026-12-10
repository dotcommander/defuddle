package elements

import (
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// --- Transform 3: Lazy-loaded image de-lazification ---

var (
	lazySrcAttrs    = []string{"data-src", "data-original", "data-lazy-src"}
	lazySrcsetAttrs = []string{"data-srcset", "data-lazy-srcset"}
)

// isSafeImageURL reports whether raw is a non-empty image URL without a
// dangerous scheme (rejects javascript:, vbscript:, and non-image or SVG data: URLs).
func isSafeImageURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "vbscript:") {
		return false
	}
	if strings.HasPrefix(lower, "data:") {
		return strings.HasPrefix(lower, "data:image/") && !strings.HasPrefix(lower, "data:image/svg+xml")
	}
	return true
}

// isSafeSrcset reports whether srcset is non-empty and free of dangerous URL schemes.
func isSafeSrcset(srcset string) bool {
	trimmed := strings.TrimSpace(srcset)
	if !isSafeImageURL(trimmed) {
		return false
	}
	matches := srcsetEntryRe.FindAllStringSubmatchIndex(trimmed, -1)
	lastEnd := 0
	for _, m := range matches {
		urlPart := trimmed[m[2]:m[3]]
		if lastEnd > 0 {
			urlPart = strings.TrimLeft(urlPart, ", ")
		}
		urlPart = strings.TrimSpace(urlPart)
		lastEnd = m[1]
		if urlPart != "" && !isSafeImageURL(urlPart) {
			return false
		}
	}
	return true
}

// transformLazyImages resolves lazy-loaded images by promoting allowlisted
// lazy attributes and removing base64/SVG placeholders.
func (p *ImageProcessor) transformLazyImages(scope *goquery.Selection) {
	scope.Find(`img[data-src], img[data-original], img[data-lazy-src], img[data-srcset], img[data-lazy-srcset], img[data-image-loader], img[loading="lazy"], img.lazy, img.lazyload`).Each(func(_ int, el *goquery.Selection) {
		src := strings.TrimSpace(el.AttrOr("src", ""))

		// Remove base64 placeholder if a better source exists
		if isBase64Placeholder(src) && hasBetterImageSource(el) {
			el.RemoveAttr("src")
		}

		// Promote allowlisted lazy attributes without overwriting valid src/srcset
		promoteImageURLAttrs(el)

		// Clean up lazy-loading artifacts
		el.RemoveClass("lazy")
		el.RemoveClass("lazyload")
		el.RemoveAttr("data-ll-status")
		el.RemoveAttr("data-src")
		el.RemoveAttr("data-srcset")
		el.RemoveAttr("loading")
	})
}

// promoteImageURLAttrs promotes allowlisted lazy src/srcset attributes onto el
// only when the target attribute is empty or (for src) a placeholder/SVG data URL.
func promoteImageURLAttrs(el *goquery.Selection) {
	if el.Length() == 0 {
		return
	}
	currentSrc := strings.TrimSpace(el.AttrOr("src", ""))
	needsSrc := currentSrc == "" || isBase64Placeholder(currentSrc) || isSVGDataURL(currentSrc)
	if needsSrc {
		promoted := false
		for _, attr := range lazySrcAttrs {
			if val, ok := el.Attr(attr); ok {
				trimmed := strings.TrimSpace(val)
				if trimmed != "" && isSafeImageURL(trimmed) {
					el.SetAttr("src", trimmed)
					el.RemoveAttr(attr)
					promoted = true
					break
				}
			}
		}
		if !promoted {
			if val, ok := el.Attr("data-image-loader"); ok {
				trimmed := strings.TrimSpace(val)
				if trimmed != "" && isSafeImageURL(trimmed) {
					el.SetAttr("src", trimmed)
					el.RemoveAttr("data-image-loader")
				}
			}
		}
	}

	if strings.TrimSpace(el.AttrOr("srcset", "")) == "" {
		for _, attr := range lazySrcsetAttrs {
			if val, ok := el.Attr(attr); ok {
				trimmed := strings.TrimSpace(val)
				if trimmed != "" && isSafeSrcset(trimmed) {
					el.SetAttr("srcset", trimmed)
					el.RemoveAttr(attr)
					break
				}
			}
		}
	}
}
